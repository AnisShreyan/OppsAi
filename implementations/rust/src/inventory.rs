use anyhow::{Context, Result, ensure};
use nix::{
    ifaddrs::getifaddrs,
    net::if_::{InterfaceFlags, if_nametoindex},
    sys::{socket::SockaddrStorage, statvfs::statvfs},
};
use serde::Serialize;
use std::{
    collections::BTreeMap,
    io,
    net::{IpAddr, Ipv4Addr, Ipv6Addr},
    path::Path,
    process::Stdio,
    time::Duration,
};
use sysinfo::{MINIMUM_CPU_UPDATE_INTERVAL, Networks, System};
use tokio::{io::AsyncReadExt, process::Command, time::timeout};

pub const INVENTORY_TIMEOUT: Duration = Duration::from_secs(3);
const MAX_OUTPUT: u64 = 8 << 20;

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Host {
    hostname: String,
    os: &'static str,
    architecture: &'static str,
    listen_address: String,
    uptime_seconds: u64,
    cpu_percent: Option<f32>,
    memory: Option<Usage>,
    data_disk: Option<Usage>,
    load_averages: Option<LoadAverages>,
    network_interfaces: Option<Vec<NetworkInterface>>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Usage {
    percent: f64,
    used_bytes: u64,
    total_bytes: u64,
}

impl Usage {
    fn new(used: u64, total: u64, available: u64) -> Option<Self> {
        let denominator = (used as f64) + (available as f64);
        (total > 0 && denominator > 0.0).then(|| Self {
            percent: 100.0 * used as f64 / denominator,
            used_bytes: used,
            total_bytes: total,
        })
    }
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct LoadAverages {
    one_minute: f64,
    five_minutes: f64,
    fifteen_minutes: f64,
}

#[derive(Serialize)]
struct NetworkInterface {
    index: u32,
    name: String,
    up: bool,
    loopback: bool,
    mtu: u64,
    addresses: Vec<String>,
}

pub fn host(directory: &Path, address: String) -> Host {
    let mut system = System::new();
    system.refresh_cpu_usage();
    system.refresh_memory();
    let memory = Usage::new(
        system.used_memory(),
        system.total_memory(),
        system.available_memory(),
    );
    let data_disk = statvfs(directory).ok().and_then(|stats| {
        let unit = stats.fragment_size();
        let total = u64::from(stats.blocks()).checked_mul(unit)?;
        let free = u64::from(stats.blocks_free()).checked_mul(unit)?;
        let available = u64::from(stats.blocks_available()).checked_mul(unit)?;
        Usage::new(total.saturating_sub(free), total, available)
    });
    let load = System::load_average();
    let load_averages = [load.one, load.five, load.fifteen]
        .into_iter()
        .all(|sample| sample.is_finite() && sample >= 0.0)
        .then_some(LoadAverages {
            one_minute: load.one,
            five_minutes: load.five,
            fifteen_minutes: load.fifteen,
        });
    let network_interfaces = network_interfaces();
    std::thread::sleep(MINIMUM_CPU_UPDATE_INTERVAL);
    system.refresh_cpu_usage();
    let cpu = system.global_cpu_usage();
    Host {
        hostname: System::host_name().unwrap_or_default(),
        os: if cfg!(target_os = "macos") {
            "darwin"
        } else {
            std::env::consts::OS
        },
        architecture: match std::env::consts::ARCH {
            "aarch64" => "arm64",
            "x86_64" => "amd64",
            arch => arch,
        },
        listen_address: address,
        uptime_seconds: System::uptime(),
        cpu_percent: cpu.is_finite().then_some(cpu),
        memory,
        data_disk,
        load_averages,
        network_interfaces,
    }
}

fn socket_ip(address: &SockaddrStorage) -> Option<IpAddr> {
    address
        .as_sockaddr_in()
        .map(|ipv4| ipv4.ip().into())
        .or_else(|| address.as_sockaddr_in6().map(|ipv6| ipv6.ip().into()))
}

fn network_interfaces() -> Option<Vec<NetworkInterface>> {
    let addresses = getifaddrs().ok()?;
    let networks = Networks::new_with_refreshed_list();
    let mut interfaces = BTreeMap::new();
    for item in addresses {
        let name = item.interface_name;
        let index = match if_nametoindex(name.as_str()) {
            Ok(index) => index,
            Err(_) => continue,
        };
        let interface = interfaces.entry(index).or_insert_with(|| NetworkInterface {
            index,
            mtu: networks.get(&name).map_or(0, |network| network.mtu()),
            name,
            up: item.flags.contains(InterfaceFlags::IFF_UP),
            loopback: item.flags.contains(InterfaceFlags::IFF_LOOPBACK),
            addresses: Vec::new(),
        });
        if let Some(address) = item.address.as_ref().and_then(socket_ip) {
            let prefix = match item.netmask.as_ref().and_then(socket_ip) {
                Some(IpAddr::V4(mask)) => u32::from(mask).count_ones(),
                Some(IpAddr::V6(mask)) => u128::from(mask).count_ones(),
                None => {
                    if address.is_ipv4() {
                        32
                    } else {
                        128
                    }
                }
            };
            interface.addresses.push(format!("{address}/{prefix}"));
        }
    }
    Some(
        interfaces
            .into_values()
            .map(|mut interface| {
                interface.addresses.sort_unstable();
                interface.addresses.dedup();
                interface
            })
            .collect(),
    )
}

pub fn discovery_sources() -> Vec<&'static str> {
    let mut sources = Vec::new();
    if cfg!(any(target_os = "linux", target_os = "macos")) {
        sources.extend(["processes", "listeners"]);
    }
    if cfg!(target_os = "linux") && Path::new("/run/systemd/system").is_dir() {
        sources.push("services");
    }
    sources
}

async fn command_text(program: &str, args: &[&str]) -> Result<String> {
    let mut child = Command::new(program)
        .args(args)
        .env_clear()
        .env("LC_ALL", "C")
        .stdin(Stdio::null())
        .stderr(Stdio::null())
        .stdout(Stdio::piped())
        .kill_on_drop(true)
        .spawn()?;
    let data = limited_text(child.stdout.take().context("open inventory output")?).await?;
    ensure!(child.wait().await?.success(), "inventory command failed");
    Ok(data)
}

async fn limited_text<R: tokio::io::AsyncRead + Unpin>(source: R) -> Result<String> {
    let mut bytes = Vec::new();
    source.take(MAX_OUTPUT + 1).read_to_end(&mut bytes).await?;
    ensure!(
        bytes.len() as u64 <= MAX_OUTPUT,
        "inventory snapshot exceeded the output limit"
    );
    Ok(String::from_utf8_lossy(&bytes).into_owned())
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ProcessPage {
    processes: Vec<Process>,
    next_after_pid: Option<i32>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Process {
    pid: i32,
    name: String,
    state: &'static str,
    cpu_percent: Option<f64>,
    memory_bytes: Option<u64>,
}

pub async fn processes(after: i32, limit: usize) -> Result<ProcessPage> {
    let name = if cfg!(target_os = "macos") {
        "ucomm="
    } else {
        "comm="
    };
    let data = timeout(
        INVENTORY_TIMEOUT,
        command_text(
            "/bin/ps",
            &[
                "-A", "-o", "pid=", "-o", "state=", "-o", "pcpu=", "-o", "rss=", "-o", name,
            ],
        ),
    )
    .await??;
    let mut processes: Vec<_> = data
        .lines()
        .filter_map(parse_process)
        .filter(|process| process.pid > after)
        .collect();
    processes.sort_unstable_by_key(|process| process.pid);
    let next_after_pid = (processes.len() > limit).then(|| processes[limit - 1].pid);
    processes.truncate(limit);
    Ok(ProcessPage {
        processes,
        next_after_pid,
    })
}

fn parse_process(mut line: &str) -> Option<Process> {
    let mut word = || {
        let content = line.trim_start_matches([' ', '\t']);
        let (word, rest) = content.split_once([' ', '\t']).unwrap_or((content, ""));
        line = rest;
        (!word.is_empty()).then_some(word)
    };
    let pid = word()?.parse::<i32>().ok()?;
    let state = match word()?.as_bytes()[0] {
        b'R' => "running",
        b'S' => "sleeping",
        b'I' => "idle",
        b'D' | b'U' => "blocked",
        b'T' | b't' => "stopped",
        b'Z' => "zombie",
        b'X' | b'x' => "dead",
        _ => "unknown",
    };
    let cpu_percent = word()?
        .parse::<f64>()
        .ok()
        .filter(|sample| sample.is_finite() && *sample >= 0.0);
    let memory_bytes = word()?
        .parse::<u64>()
        .ok()
        .and_then(|kib| kib.checked_mul(1024));
    Some(Process {
        pid,
        name: line.trim().to_owned(),
        state,
        cpu_percent,
        memory_bytes,
    })
}

#[derive(Serialize)]
pub struct Listener {
    family: &'static str,
    address: String,
    port: u16,
}

pub async fn listeners() -> Result<Vec<Listener>> {
    let mut sockets = timeout(INVENTORY_TIMEOUT, async {
        if cfg!(target_os = "macos") {
            let data = command_text("/usr/sbin/netstat", &["-anW", "-p", "tcp"]).await?;
            return parse_netstat(&data);
        }
        ensure!(
            cfg!(target_os = "linux"),
            "listener inventory is unsupported"
        );
        let mut sockets = proc_listeners("/proc/net/tcp", "ipv4").await?;
        sockets.extend(proc_listeners("/proc/net/tcp6", "ipv6").await?);
        Ok(sockets)
    })
    .await??;
    sockets.sort_by(|a, b| {
        (
            a.port,
            a.family,
            a.address
                .split('%')
                .next()
                .and_then(|ip| ip.parse::<IpAddr>().ok()),
            &a.address,
        )
            .cmp(&(
                b.port,
                b.family,
                b.address
                    .split('%')
                    .next()
                    .and_then(|ip| ip.parse::<IpAddr>().ok()),
                &b.address,
            ))
    });
    Ok(sockets)
}

async fn proc_listeners(path: &str, family: &'static str) -> Result<Vec<Listener>> {
    let file = match tokio::fs::File::open(path).await {
        Ok(file) => file,
        Err(error) if family == "ipv6" && error.kind() == io::ErrorKind::NotFound => {
            return Ok(Vec::new());
        }
        Err(error) => return Err(error.into()),
    };
    parse_proc_listeners(&limited_text(file).await?, family)
}

fn parse_proc_listeners(data: &str, family: &'static str) -> Result<Vec<Listener>> {
    let mut sockets = Vec::new();
    for line in data.lines() {
        let mut fields = line.split_whitespace();
        let endpoint = fields.nth(1);
        if fields.nth(1) != Some("0A") {
            continue;
        }
        let (ip, port) = endpoint
            .and_then(|entry| entry.split_once(':'))
            .context("invalid kernel endpoint")?;
        let port = u16::from_str_radix(port, 16)?;
        let size = if family == "ipv4" { 4 } else { 16 };
        ensure!(port > 0 && ip.len() == size * 2, "invalid kernel listener");
        let mut bytes = [0; 16];
        for (source, destination) in ip
            .as_bytes()
            .as_chunks::<8>()
            .0
            .iter()
            .zip(bytes.as_chunks_mut::<4>().0)
        {
            let word = u32::from_str_radix(std::str::from_utf8(source)?, 16)?;
            *destination = word.to_ne_bytes();
        }
        let address = if size == 4 {
            Ipv4Addr::new(bytes[0], bytes[1], bytes[2], bytes[3]).to_string()
        } else {
            Ipv6Addr::from(bytes).to_string()
        };
        sockets.push(Listener {
            family,
            address,
            port,
        });
    }
    Ok(sockets)
}

fn parse_netstat(data: &str) -> Result<Vec<Listener>> {
    let mut sockets = Vec::new();
    for line in data.lines() {
        let mut fields = line.split_whitespace();
        let family = match fields.next() {
            Some("tcp4") => "ipv4",
            Some("tcp6") => "ipv6",
            Some("tcp46") => "dualStack",
            _ => continue,
        };
        let endpoint = fields.nth(2);
        if fields.nth(1) != Some("LISTEN") {
            continue;
        }
        let (host, port) = endpoint
            .and_then(|entry| entry.rsplit_once('.'))
            .context("invalid netstat endpoint")?;
        let port: u16 = port.parse()?;
        ensure!(port > 0, "invalid listener port");
        let address = if host == "*" {
            if family == "ipv4" {
                "0.0.0.0".into()
            } else {
                "::".into()
            }
        } else if let Some((ip, scope)) = host.split_once('%') {
            format!("{}%{scope}", ip.parse::<Ipv6Addr>()?)
        } else {
            host.parse::<IpAddr>()?.to_string()
        };
        sockets.push(Listener {
            family,
            address,
            port,
        });
    }
    Ok(sockets)
}

#[derive(Default, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Service {
    name: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    description: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    load_state: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    active_state: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    sub_state: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    unit_file_state: String,
}

#[derive(Default, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ServiceDetail {
    #[serde(flatten)]
    service: Service,
    #[serde(skip_serializing_if = "Option::is_none")]
    main_pid: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    tasks_current: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    memory_bytes: Option<u64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    cpu_time_seconds: Option<f64>,
}

fn systemctl() -> &'static str {
    if Path::new("/usr/bin/systemctl").exists() {
        "/usr/bin/systemctl"
    } else {
        "/bin/systemctl"
    }
}

pub fn valid_service_name(name: &str) -> bool {
    let Some(stem) = name.strip_suffix(".service") else {
        return false;
    };
    name.len() <= 255
        && !stem.is_empty()
        && !stem.starts_with('@')
        && stem
            .bytes()
            .all(|ch| ch.is_ascii_alphanumeric() || b":_.@\\-".contains(&ch))
}

pub async fn services() -> Result<Vec<Service>> {
    let executable = systemctl();
    let flags = [
        "--system",
        "--type=service",
        "--no-pager",
        "--no-legend",
        "--no-ask-password",
        "--plain",
        "--full",
    ];
    let loaded = command_text(
        executable,
        &[flags.as_slice(), &["list-units", "--all"]].concat(),
    )
    .await?;
    let installed = command_text(
        executable,
        &[flags.as_slice(), &["list-unit-files", "*.service"]].concat(),
    )
    .await?;
    merge_services(&loaded, &installed)
}

fn merge_services(loaded: &str, installed: &str) -> Result<Vec<Service>> {
    let mut by_name = BTreeMap::new();
    for line in loaded.lines() {
        let mut fields = line.split_whitespace();
        let name = match fields.next() {
            Some("●") => fields.next(),
            name => name,
        };
        let Some(name) = name.filter(|name| valid_service_name(name)) else {
            continue;
        };
        by_name.insert(
            name,
            Service {
                name: name.into(),
                load_state: fields.next().context("missing service load state")?.into(),
                active_state: fields
                    .next()
                    .context("missing service active state")?
                    .into(),
                sub_state: fields.next().context("missing service substate")?.into(),
                description: fields.collect::<Vec<_>>().join(" "),
                ..Service::default()
            },
        );
    }
    for line in installed.lines() {
        let mut fields = line.split_whitespace();
        let Some(name) = fields.next().filter(|name| valid_service_name(name)) else {
            continue;
        };
        let service = by_name.entry(name).or_insert_with(|| Service {
            name: name.into(),
            ..Service::default()
        });
        service.unit_file_state = fields.next().context("missing unit file state")?.into();
    }
    Ok(by_name.into_values().collect())
}

pub async fn service_detail(name: &str) -> Result<Option<ServiceDetail>> {
    let Some(service) = services()
        .await?
        .into_iter()
        .find(|service| service.name == name)
    else {
        return Ok(None);
    };
    let detail = ServiceDetail {
        service,
        ..ServiceDetail::default()
    };
    if detail.service.load_state.is_empty() || detail.service.load_state == "not-found" {
        return Ok(Some(detail));
    }
    let data = command_text(systemctl(), &[
        "--system", "--no-pager", "--no-ask-password", "--all",
        "--property=Id,Description,LoadState,ActiveState,SubState,UnitFileState,MainPID,TasksCurrent,MemoryCurrent,CPUUsageNSec",
        "--", "show", name,
    ]).await?;
    Ok(Some(parse_detail(detail, &data)?))
}

fn parse_detail(mut detail: ServiceDetail, data: &str) -> Result<ServiceDetail> {
    let mut id = "";
    let mut load_state = "";
    for (key, value) in data.lines().filter_map(|line| line.split_once('=')) {
        match key {
            "Id" => id = value,
            "Description" => detail.service.description = value.into(),
            "LoadState" => load_state = value,
            "ActiveState" => detail.service.active_state = value.into(),
            "SubState" => detail.service.sub_state = value.into(),
            "UnitFileState" => detail.service.unit_file_state = value.into(),
            "MainPID" => detail.main_pid = counter(value).filter(|pid| *pid > 0),
            "TasksCurrent" => detail.tasks_current = counter(value),
            "MemoryCurrent" => detail.memory_bytes = counter(value),
            "CPUUsageNSec" => detail.cpu_time_seconds = counter(value).map(|ns| ns as f64 / 1e9),
            _ => {}
        }
    }
    ensure!(
        id == detail.service.name && !load_state.is_empty(),
        "systemctl did not return the selected service"
    );
    detail.service.load_state = load_state.into();
    Ok(detail)
}

fn counter(value: &str) -> Option<u64> {
    value.parse().ok().filter(|value| *value != u64::MAX)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_linux_tcp_tables_and_filters_connections() {
        let listeners = parse_proc_listeners(
            "0: 0100007F:1F90 00000000:0000 0A\n1: 0100007F:1F91 00000000:0000 01",
            "ipv4",
        )
        .unwrap();
        assert_eq!(listeners.len(), 1);
        assert_eq!(listeners[0].address, "127.0.0.1");
        assert_eq!(listeners[0].port, 8080);
        let listeners =
            parse_proc_listeners("0: 00000000000000000000000001000000:0050 00:00 0A", "ipv6")
                .unwrap();
        assert_eq!(listeners[0].address, "::1");
    }

    #[test]
    fn merges_unit_files_and_only_exposes_selected_properties() {
        let mut units = merge_services(
            "demo.service loaded active running Demo worker",
            "offline.service disabled\ndemo.service enabled",
        )
        .unwrap();
        assert_eq!(units[1].name, "offline.service");
        assert!(units[1].load_state.is_empty());
        let detail = parse_detail(
            ServiceDetail { service: units.remove(0), ..ServiceDetail::default() },
            "Id=demo.service\nLoadState=loaded\nMainPID=123\nTasksCurrent=2\nMemoryCurrent=[not set]\nCPUUsageNSec=2000000000\nEnvironment=private",
        ).unwrap();
        assert_eq!(detail.main_pid, Some(123));
        assert_eq!(detail.memory_bytes, None);
        assert_eq!(detail.cpu_time_seconds, Some(2.0));
        assert!(!serde_json::to_string(&detail).unwrap().contains("private"));
        assert!(!valid_service_name("--help"));
        assert!(!valid_service_name("../demo.service"));
    }
}

use anyhow::{Context, Result, ensure};
use serde_json::Value;
use std::{env, net::SocketAddr, path::PathBuf};

const SCHEMA: &str = include_str!("../../../contracts/config.schema.json");

pub struct Config {
    pub addr: SocketAddr,
    pub data_dir: PathBuf,
    pub log_level: i64,
}

impl Config {
    pub fn load() -> Result<Self> {
        let schema: Value = serde_json::from_str(SCHEMA)?;
        let setting = |name: &str| -> Result<String> {
            match env::var(name) {
                Ok(value) if !value.is_empty() => Ok(value),
                Err(env::VarError::NotUnicode(_)) => anyhow::bail!("{name} must be valid UTF-8"),
                _ => Ok(schema["properties"][name]["default"]
                    .as_str()
                    .with_context(|| format!("missing shared default for {name}"))?
                    .to_owned()),
            }
        };
        let raw = setting("OPPS_ADDR")?;
        let addr: SocketAddr = raw
            .parse()
            .context("OPPS_ADDR must be a numeric loopback address and port from 1 to 65535")?;
        ensure!(
            addr.ip().to_canonical().is_loopback()
                && addr.port() > 0
                && raw.rsplit(':').next() == Some(&addr.port().to_string()),
            "OPPS_ADDR must be a numeric loopback address and port from 1 to 65535"
        );
        let level = setting("OPPS_LOG_LEVEL")?;
        let (name, offset) = match level.find(['+', '-']) {
            Some(index) => (
                &level[..index],
                level[index..]
                    .parse::<i64>()
                    .context("OPPS_LOG_LEVEL has an invalid offset")?,
            ),
            None => (level.as_str(), 0),
        };
        let base: i64 = match name.to_ascii_lowercase().as_str() {
            "debug" => -4,
            "info" => 0,
            "warn" => 4,
            "error" => 8,
            _ => anyhow::bail!("OPPS_LOG_LEVEL has an unknown level"),
        };
        Ok(Self {
            addr,
            data_dir: PathBuf::from(setting("OPPS_DATA_DIR")?),
            log_level: base
                .checked_add(offset)
                .context("OPPS_LOG_LEVEL offset is out of range")?,
        })
    }
}

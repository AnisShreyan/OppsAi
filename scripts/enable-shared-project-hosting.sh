#!/usr/bin/env bash
# Configure the guided Nginx dashboard site for sandboxed project URLs.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 077
[[ $EUID == 0 && -d /run/systemd/system ]] || { echo 'Run as root on the installed VPS.' >&2; exit 1; }
config=/etc/oppsai/config.json
site=/etc/nginx/conf.d/oppsai.conf
[[ -f $config && ! -L $config && -f $site && ! -L $site ]] ||
  { echo 'Expected the guided dashboard Nginx site and configuration.' >&2; exit 1; }
backup=$(mktemp -d /var/backups/oppsai-shared-projects.XXXXXXXX)
cp -p "$config" "$backup/config.json"
cp -p "$site" "$backup/oppsai.conf"
cp -p "$config" "$backup/config.new"
cp -p "$site" "$backup/site.new"
domain=$(python3 - "$backup/config.new" "$backup/site.new" <<'PY'
import ipaddress, json, re, sys
from urllib.parse import urlsplit
cfg_path, site_path = sys.argv[1:]
with open(cfg_path) as f:
    cfg = json.load(f)
origin = urlsplit(cfg["origin"])
domain = origin.hostname
if origin.scheme != "https" or not domain or origin.port not in (None, 443) or not re.fullmatch(r"[a-zA-Z0-9.-]+", domain):
    sys.exit("Expected the configured HTTPS dashboard hostname.")
listener = cfg.get("staticListen") or "127.0.0.1:8090"
host, port = listener.rsplit(":", 1)
ip = ipaddress.ip_address(host.strip("[]"))
if not ip.is_loopback or not port.isdecimal() or not 1 <= int(port) <= 65535:
    sys.exit("Expected a valid loopback project listener.")
for other in (cfg.get("listen"), cfg.get("projectListen")):
    if other and int(other.rsplit(":", 1)[1]) == int(port):
        sys.exit("Project listener conflicts with another listener.")
upstream = f"[{ip}]:{port}" if ip.version == 6 else f"{ip}:{port}"
with open(site_path) as f:
    site = f.read()
if not re.search(r"server_name\s+" + re.escape(domain) + r"\s*;", site):
    sys.exit("The configured dashboard hostname was not found in the Nginx site.")
begin, end = "# BEGIN OPPSAI SHARED PROJECTS", "# END OPPSAI SHARED PROJECTS"
if begin in site or end in site:
    site, count = re.subn(r"(?ms)^\s*" + re.escape(begin) + r".*?^\s*" + re.escape(end) + r"[^\n]*\n", "\n", site)
    if count != 1:
        sys.exit("Unexpected managed project location markers.")
if re.search(r"location\s+(?:\^~\s+)?/p/", site):
    sys.exit("An existing project location requires manual review.")
location = f"""
    {begin}
    location ^~ /p/ {{
        proxy_pass http://{upstream};
        proxy_http_version 1.1;
        proxy_set_header Host {domain};
        proxy_set_header Cookie "";
        proxy_set_header Authorization "";
        proxy_set_header Proxy-Authorization "";
        proxy_set_header X-CSRF-Token "";
        proxy_hide_header Set-Cookie;
        proxy_hide_header Clear-Site-Data;
        proxy_hide_header Content-Security-Policy;
        proxy_ignore_headers X-Accel-Redirect;
        add_header Content-Security-Policy "sandbox allow-scripts allow-forms; object-src 'none'; base-uri 'none'; frame-ancestors 'none'" always;
        add_header X-Content-Type-Options nosniff always;
        add_header Cache-Control no-store always;
        proxy_read_timeout 3600s;
    }}
    {end}
"""
site, count = re.subn(r"(?m)^(\s*)location\s+/\s*\{", lambda m: location + m.group(0), site)
if count != 1:
    sys.exit("Expected one guided dashboard root location.")
cfg["staticListen"] = listener
cfg["staticOrigin"] = cfg["origin"]
cfg["sharedProjectOrigin"] = True
with open(cfg_path, "w") as f:
    json.dump(cfg, f, indent=2)
    f.write("\n")
with open(site_path, "w") as f:
    f.write(site)
print(domain)
PY
)
rollback() {
  trap - EXIT
  cp -p "$backup/config.json" "$config"
  cp -p "$backup/oppsai.conf" "$site"
  systemctl restart oppsai.service
  nginx -t && systemctl reload nginx
  echo "Restored dashboard settings from $backup." >&2
}
trap rollback EXIT
cp -p "$backup/site.new" "$site"
nginx -t
cp -p "$backup/config.new" "$config"
systemctl restart oppsai.service
systemctl reload nginx
for attempt in {1..15}; do
  if runuser -u oppsai -- /usr/local/bin/oppsai doctor --config "$config" &&
    curl --disable -fsS --noproxy '*' --max-time 4 --resolve "$domain:443:127.0.0.1" "https://$domain/healthz" >/dev/null; then
    if ! curl --disable -sS --noproxy '*' --max-time 4 --resolve "$domain:443:127.0.0.1" \
      -D "$backup/probe.headers" -o /dev/null "https://$domain/p/oppsai-probe-not-found/" ||
      ! grep -qi '^Content-Security-Policy: sandbox allow-scripts allow-forms;' "$backup/probe.headers"; then
      echo 'Public project route did not return the expected sandbox policy.' >&2
      exit 1
    fi
    trap - EXIT
    echo "Project URLs use https://$domain/p/PROJECT_ID/. Backup: $backup"
    exit 0
  fi
  sleep 1
done
exit 1

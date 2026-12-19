# EC2 SSH & Deployment Context (`ap-south-1` Mumbai)

Quick reference for connecting to the EC2 instance and deploying additional services (such as the Golang mock bank API).

## Connection Details
- **Host / IP:** `13.201.186.110`
- **Domain (Caddy TLS):** `https://13.201.186.110.sslip.io`
- **User:** `ubuntu`
- **OS:** Ubuntu 26.04.1 LTS (`t3.small`, `ap-south-1`)
- **SSH Key:** `/Users/vishalkumar/voice-agent/auvoice-mumbai.pem`

```bash
chmod 600 /Users/vishalkumar/voice-agent/auvoice-mumbai.pem
ssh -i /Users/vishalkumar/voice-agent/auvoice-mumbai.pem ubuntu@13.201.186.110
```

## Existing Services on the VM
- **Voice Agent (`auvoice.service`):**
  - Directory: `/home/ubuntu/auvoice`
  - Runs `./start.sh` on `localhost:8000`
  - Logs: `sudo journalctl -u auvoice -f`
  - Restart: `sudo systemctl restart auvoice`
- **Reverse Proxy (`caddy.service`):**
  - Config: `/etc/caddy/Caddyfile` (proxies `13.201.186.110.sslip.io` → `localhost:8000`)
  - Reload: `sudo systemctl reload caddy`

## Open Security Group Ports
- **TCP:** `22` (SSH), `80` (HTTP), `443` (HTTPS/WSS) — `0.0.0.0/0`
- **UDP:** `1024-65535` (WebRTC media) — `0.0.0.0/0`

## Deploying the Golang Mock Bank API
1. Run the Go service on an internal port (e.g. `localhost:8080`) managed by `systemd` (e.g. `/etc/systemd/system/mock-bank.service`).
2. `auvoice` can call it directly at `http://localhost:8080` with zero extra firewall rules.
3. If external HTTPS access is also needed, add a route in `/etc/caddy/Caddyfile` (e.g. `handle_path /bank/* { reverse_proxy localhost:8080 }`) and run `sudo systemctl reload caddy`.

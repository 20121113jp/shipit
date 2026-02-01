Repository: https://github.com/20121113jp/shipit

# Shipit (OnePush)

Shipit is a single-binary deployer for VPS: SSL, reverse proxy, Git webhook deploys.

This directory contains a Go CLI/HTTP server prototype. It listens for GitHub webhooks and runs a safe deploy workflow:

- If `SHIPIT_REPO` env var is set, it will clone that repo into the `workdir` (default `/tmp/shipit/app`).
- If a `shipit/deploy.sh` exists in the repo, it will execute it.

Usage (local):

```bash
cd apps/shipit
go build ./cmd/shipit
./shipit -port 8080 -workdir /tmp/shipit -secret your_webhook_secret
```

Docker:

```bash
docker build -t shipit:dev .
docker run -e SHIPIT_REPO=https://github.com/your/repo -p 8080:8080 shipit:dev
```

Notes:
- This is a prototype scaffold. TLS/autocert and process supervision are TODOs.

TLS / autocert:

You can enable automatic TLS via Let's Encrypt by providing `-autocert-domain` and a writable cache directory:

```bash
./shipit -port 443 -autocert-domain example.com -autocert-cache /var/lib/shipit/autocert -workdir /var/lib/shipit -secret your_webhook_secret
```

Systemd unit (example):

```ini
[Unit]
Description=Shipit deploy agent
After=network.target

[Service]
User=shipit
ExecStart=/usr/local/bin/shipit -port 443 -autocert-domain example.com -autocert-cache /var/lib/shipit/autocert -workdir /var/lib/shipit -secret YOURSECRET
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

Reverse proxy helper:

Shipit includes a simple reverse proxy endpoint for development: `/proxy?target=http://localhost:8000/` which forwards requests to the target host. This is intended for testing only; use a hardened proxy in production.

# Shipit (OnePush)

Shipit is a single-binary deployer for VPS: SSL, reverse proxy, Git webhook deploys.

This directory contains a minimal Go CLI proof-of-concept.

Run:

```bash
go run ./cmd/shipit
```

# Security Policy

## Reporting a vulnerability

Please report security issues privately to the repository owner instead of
opening a public issue. Include the affected version, a description of the
impact and steps to reproduce.

## Notes for operators

- The panel talks to the Docker socket, which is root-equivalent: bind the
  panel behind a firewall, a VPN (e.g. Tailscale) or an authenticating
  reverse proxy, and never expose it to the open internet.
- Panel credentials are generated on first install and stored in `.env`
  (mode `600`). Proxy secrets live in the panel database — treat backups
  (`panel.db`) as secret material.
- Enable TOTP 2FA for panel admins from the dashboard.

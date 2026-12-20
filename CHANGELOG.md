# Changelog

All notable user-visible changes are documented here.

## Unreleased

- `usb-quic doctor [server|client]` and the Doctor tab check Linux USB drivers,
  mTLS files, USB/IP connectivity and optional direct QUIC authentication.

- `usb-quic tui [server|client]` opens interactive USB device dashboards
  with search, confirmed actions, and certificate validity information.
  English and Russian are selected automatically or with `--lang en|ru`.
- The Certificates tab supports CA creation, issuance, installation, rotation,
  revocation and CRL refresh, with a 30-day expiration warning.

- `usb-quic cert revoke` and `cert crl` maintain signed revocation lists.
  `usb-quicd --tls-crl` checks peer certificates against a local CRL.
- `usb-quic cert` creates signing CAs, issues server and client identities,
  inspects PEM bundles, and installs or rotates systemd credentials.
- QUIC supports verified TLS 1.3 and mTLS with PEM identities and CA bundles.
- The QUIC client TCP listener defaults to loopback. Use `--tcp-listen` to override.
- Both systemd units now require credentials. Install the three files for each
  host and migrate existing `.env` files before restarting (see README).

## v0.1.0

First preview release.

### Included

- `usb-quic` CLI with common `usbip`-compatible workflows.
- `usb-quicd` client/server proxy service.
- TCP and experimental QUIC stream forwarding.
- Linux `amd64` and `arm64` release archives.
- Installer, optional `usbip` replacement symlink, and disabled-by-default
  systemd services.
- USB vendor and product name lookup through the system `usb.ids` database.

### Known limitations

- QUIC requires development-only insecure TLS.
- Real-hardware and cross-distribution compatibility are not guaranteed.
- Interrupted USB/IP sessions are not recovered.
- `usbip list -d` gadget discovery is not implemented.

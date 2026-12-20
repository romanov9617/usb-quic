# usb-quic

Languages: English | [Русский](README.ru.md)

`usb-quic` is an experimental Linux USB/IP-over-QUIC proxy and a mostly
compatible replacement for common `usbip` CLI workflows.

The project currently provides:

- `usb-quic`: operator CLI compatible with common `usbip` commands;
- `usb-quicd`: foreground proxy service for client and server machines;
- release archives for Linux `amd64` and `arm64`;
- optional drop-in `/usr/local/bin/usbip` symlink;
- optional systemd client and server services.

## Status

QUIC supports TLS 1.3 and mutual authentication (mTLS). The systemd examples
require mTLS. The project remains experimental.

Verified by automated tests:

- USB/IP `DEVLIST` and `IMPORT` protocol handling;
- local `vhci_hcd`, `usbip-host`, and sysfs adapters using fixtures;
- TCP and QUIC stream forwarding;
- TLS and mTLS, including rejection of wrong names and untrusted certificates;
- CLI behavior for `list`, `attach`, `detach`, `bind`, `unbind`, and `port`.

Not guaranteed:

- production security or hostile-network use;
- recovery of an interrupted USB/IP session;
- `usbip list -d` gadget discovery;
- compatibility with every kernel and USB device;
- unattended end-to-end operation on real hardware.

For that reason, the recommended first public release is `v0.1.0`, not
`v1.0.0`.

## Installation

Download the archive for your architecture from GitHub Releases, verify it,
extract it, and run:

```bash
sha256sum -c SHA256SUMS --ignore-missing
tar -xzf usb-quic_v0.1.0_linux_amd64.tar.gz
cd usb-quic_v0.1.0_linux_amd64
sudo ./install.sh
```

This installs:

- `/usr/local/bin/usb-quic`
- `/usr/local/bin/usb-quicd`
- disabled `usb-quic-client.service` and `usb-quic-server.service`
- configuration examples under `/etc/usb-quic`

The installer does not start a service because the server address and security
policy cannot be chosen safely automatically.

### Replace the `usbip` command

To create `/usr/local/bin/usbip` as a symlink to `usb-quic`:

```bash
sudo ./install.sh --replace-usbip
```

This works more reliably than a shell alias, including with `sudo`. The stock
binary remains available at its original path, commonly `/usr/sbin/usbip`.

## Service Setup

### Certificates and trust

The services require systemd with `LoadCredential=` and `%d` support.
Provision identities from your PKI or use `usb-quic cert` below. Use PEM chains (leaf first, then
intermediates) and matching unencrypted PEM keys. Keep CA private keys off
both hosts.

| Host | Identity | Trusted PEM bundle |
|---|---|---|
| Server | `server.pem` (`serverAuth`, DNS or IP SAN), `server.key` | `client-ca.pem` for clients |
| Client | `client.pem` (`clientAuth`), `client.key` | `server-ca.pem` for servers |

Use a dedicated client CA: all accepted clients can access all exported
devices. Anyone reaching the client's local TCP port can use its identity.
Keep that port on loopback and block external TCP access to stock `usbipd`
on port `3240` to prevent bypassing mTLS.

systemd supplies these files to the dynamic service user in its credentials
directory. On upgrade, migrate old `.env` files using the new examples and
install all three required files per host before restarting. To rotate files,
replace them and restart the affected service. This interrupts USB/IP sessions;
reattach devices afterwards. For CA rotation, deploy overlapping trust bundles,
rotate identities, then remove old roots, restarting affected services at each
step. Local CRL checking is opt-in (see below).

### Managing certificates

On a protected signing host, create separate CAs for each role. Replace
`usb.example.org` with the server DNS name or IP. Give each additional
client a unique name and output directory.

```bash
usb-quic cert init-ca --name "USB servers" --out server-ca
usb-quic cert init-ca --name "USB clients" --out client-ca
usb-quic cert issue server --ca-dir server-ca --name usb.example.org --out gateway
usb-quic cert issue client --ca-dir client-ca --name laptop-01 --out laptop
usb-quic cert inspect gateway/server.pem
```

`init-ca` creates `ca.pem` and `ca.key`. Default validity is 3650 days for
CAs and 90 days for leaves (override with `--days`). Each issuance generates
a fresh Ed25519 key. `--out` must not exist. `inspect` displays dates, SANs
and SHA-256 fingerprints for each PEM certificate without verifying trust.

Securely transfer only `gateway` and `client-ca/ca.pem` to the server and
`laptop` and `server-ca/ca.pem` to the client. Verify CA fingerprints over
an independent channel. Keep both `ca.key` files on the signing host.

```bash
# On the server
sudo usb-quic cert install server --cert gateway/server.pem \
  --key gateway/server.key --peer-ca client-ca/ca.pem

# On the client
sudo usb-quic cert install client --cert laptop/client.pem \
  --key laptop/client.key --peer-ca server-ca/ca.pem
```

`install` creates the three files listed above under `/etc/usb-quic` (or
`--dir`) with mode `0600`, refusing to overwrite files. Skip the `sudo install`
steps below and configure `.env`. To rotate, issue a fresh pair into a new
directory, transfer it to the target host and run, for example:

```bash
sudo usb-quic cert rotate server --cert gateway-next/server.pem \
  --key gateway-next/server.key --peer-ca client-ca/ca.pem
sudo systemctl restart usb-quic-server.service
```

`rotate` requires all three existing files. Files are replaced individually;
restart only after a successful update. Use `rotate client` and
`usb-quic-client.service` for clients. Rotation does not revoke prior certificates.

### Revoking a certificate

Keep a public copy of each issued certificate. On the signing host, revoke
the leaf using its public PEM; its private key is not needed:

```bash
usb-quic cert revoke --ca-dir client-ca --cert laptop/client.pem
```

The resulting signed `client-ca/ca.crl.pem` is the **complete revocation
history**. Back it up with the CA. Do not delete it or restore an older copy;
a missing file starts a new list. Use `usb-quic cert crl --ca-dir client-ca`
to initialize an empty list or refresh an existing one. Republish before
`Next update` (at most 30 days) and immediately after each revocation.

Transfer only the latest `ca.crl.pem` to the server. For systemd:

```bash
sudo install -o root -g root -m 0600 ca.crl.pem /etc/usb-quic/client.crl.pem
sudo systemctl edit usb-quic-server.service
```

Configure this drop-in once:

```ini
[Service]
LoadCredential=client.crl.pem:/etc/usb-quic/client.crl.pem
```

Append `--tls-crl client.crl.pem` to `USB_QUIC_ARGS` in `/etc/usb-quic/server.env`.
After every file update, run `sudo systemctl restart usb-quic-server.service`
to load the CRL and terminate all active sessions. Existing connections
retain access until restart. Without systemd pass an absolute path to `--tls-crl`.

For server revocation, use `server-ca` and `gateway/server.pem`, distribute
the CRL to each client and configure `usb-quic-client.service` and `client.env`.
`--tls-crl` requires `--tls-client-ca` on servers or `--tls-ca` on clients.
One full CRL covering the direct leaf issuer is supported. Other issuers
are rejected even if present in the CA bundle. Invalid or expired lists
prevent startup; expiration at runtime blocks new TLS handshakes. Without
the flag no revocation checking occurs.

### Running without systemd

```bash
# Server requiring client authentication
usb-quicd --transport quic-server --quic-listen 0.0.0.0:4242 \
  --tls-cert server.pem --tls-key server.key --tls-client-ca client-ca.pem

# Client
usb-quicd --transport quic-client --quic-server usb.example.org:4242 \
  --tls-ca server-ca.pem --tls-cert client.pem --tls-key client.key
```

The client checks the `--quic-server` host against the certificate SAN.
Use `--tls-server-name usb.example.org` when dialing an IP with a DNS
certificate. `--tls-ca` replaces the default system roots. Server verification
occurs on the first local TCP connection.

For server-only TLS, replace `--tls-client-ca client-ca.pem` with
`--tls-server-only` on the server and omit `--tls-cert` and `--tls-key`
on the client. Anyone reaching the server can then connect without credentials.
Both peers must use matching modes. `--insecure-dev-tls` disables server
verification and is for local testing only, without `--tls-*` options.
`--transport tcp` is plaintext.

### systemd setup

### Server machine

The stock `usbipd` must be installed, running, and exporting the required USB
devices. Configure and start the server-side proxy:

```bash
sudo install -o root -g root -m 0600 server.pem server.key client-ca.pem /etc/usb-quic/
sudo cp /etc/usb-quic/server.env.example /etc/usb-quic/server.env
sudo systemctl enable --now usb-quic-server.service
sudo systemctl status usb-quic-server.service
```

The example listens for QUIC on UDP port `4242` and forwards streams to stock
`usbipd` at `127.0.0.1:3240`. Allow UDP port `4242` in the firewall if needed.

### Client machine

Replace `SERVER_ADDRESS` with a name or IP in the server SAN before enabling:

```bash
sudo install -o root -g root -m 0600 client.pem client.key server-ca.pem /etc/usb-quic/
sudo cp /etc/usb-quic/client.env.example /etc/usb-quic/client.env
sudo editor /etc/usb-quic/client.env
sudo systemctl enable --now usb-quic-client.service
sudo systemctl status usb-quic-client.service
```

The client example exposes the proxy only on `127.0.0.1:3240`. Query it with:

```bash
usb-quic list -r 127.0.0.1
```

Kernel operations such as `attach`, `detach`, `bind`, and `unbind` may require
root privileges and the appropriate kernel modules.

## Diagnostics

```bash
usb-quic doctor server
usb-quic doctor client
usb-quic doctor client --quic-server 192.0.2.10:4242 --tls-server-name usb.example.org
```

The default role is client. Doctor reads the kernel release, checks
`usbip-host` on servers or `vhci_hcd` on clients, and requests a USB/IP device
list from `127.0.0.1:3240` (override with `--remote` and `--tcp-port`).
An empty device list is a valid response. To verify QUIC and mTLS directly,
pass `--quic-server` on the client for a second device list request over
an authenticated connection. Each network probe has a three-second timeout.

Doctor checks the packaged mTLS layout in `/etc/usb-quic` or `--cert-dir`,
not the live process configuration. It needs read access to the private key
to check the certificate/key pair. It checks role, validity, key permissions,
peer CAs and the signature and dates of `client.crl.pem` on servers or
`server.crl.pem` on clients, if present. `--tls-crl FILE` requires a specific CRL.

Results are `OK`, `WARN`, `FAIL` or `SKIP`. Any failure produces exit code 1.
In the TUI open **Doctor** and press `r` to repeat checks. The `tui` command
accepts the same network probe flags as `doctor`.

## Terminal dashboards (TUI)

Run `usb-quic tui` to choose a role or open a dashboard directly:

```bash
usb-quic tui server
usb-quic tui client
usb-quic tui client --remote 127.0.0.1 --tcp-port 13240
usb-quic tui --lang ru
```

The dashboards and `tui` help automatically select Russian for a Russian
locale (`LC_ALL`, then `LC_MESSAGES`, then `LANG`) and English otherwise.
Override with `--lang ru` or `--lang en`. Russian keyboard shortcuts include
`д`/`н` for yes/no, `к` to refresh, `й` to quit and `о`/`л` for down/up.

- **Server** lists local devices and those bound to `usbip-host`. Select a
  device and press Enter to export it or stop exporting it.
- **Client** uses Remote to attach devices and Ports to detach them. It
  defaults to the local TCP proxy at `127.0.0.1:3240`. `--remote` targets
  USB/IP, not the QUIC listener. Start the proxy separately.
- **Certificates** shows the local identity and peer CA from `/etc/usb-quic`
  or `--cert-dir` and flags certificates expiring within 30 days.

Use ↑/↓ or `j`/`k` to select, Tab or ←/→ to change tabs, `/` to filter,
and `r` to refresh. Enter prompts for confirmation: `y` applies, `n` cancels.
Esc clears the filter or returns to the role picker. Press `q` to quit.
Changing USB state requires the same sysfs permissions as the CLI.
Minimum terminal size: 56×14.

### Managing certificates in the TUI

Select **Certificates** and press Enter, even before the first installation.
The role determines the issued certificate: `tui server` asks for a DNS name
or IP, `tui client` for the client name.

- On the signing host, create a CA and issue a certificate. Supply the CA
  directory containing `ca.pem` and `ca.key` and a new output directory.
- On the target host, install or rotate credentials. Provide **file paths**
  for the certificate, private key and peer CA bundle. Files are installed
  into `--cert-dir`. Restart the corresponding service manually.
- To revoke a certificate on the signing host, supply the CA directory and
  public leaf certificate path. Distribute the updated `ca.crl.pem` and
  restart the verifying proxy (see “Revoking a certificate”).

Tab and ↑/↓ move between fields. Enter on the last field opens a review.
Press `y` to apply, `n` to edit or Esc to go back.

## CLI

Common commands:

```bash
usb-quic list -l
usb-quic list -r HOST
sudo usb-quic attach -r HOST -b BUSID
sudo usb-quic detach -p PORT
usb-quic port
sudo usb-quic bind -b BUSID
sudo usb-quic unbind -b BUSID
```

USB vendor and product names are loaded from a system `usb.ids` database when
available.

Run `usb-quicd --help` for proxy service options. Running `usb-quicd` without
an explicit `--transport` fails instead of selecting a potentially unsafe
network configuration.

## Development

```bash
make build
make test
```

Local binaries are written to `dist/usb-quic` and `dist/usb-quicd`.

Release procedure and `v1.0.0` requirements are documented in
[docs/RELEASING.md](docs/RELEASING.md).

## Uninstall

From an extracted release archive:

```bash
sudo ./uninstall.sh
```

Configuration under `/etc/usb-quic` is preserved.

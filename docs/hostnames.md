# Static hostnames on the LAN (Google Nest / Google Wifi)

Goal: reach machines on the network by name (e.g. `geocode:9900`) instead of a
raw IP address.

## The constraint: Google Mesh

Google Nest Wifi / Google Wifi **does not run a configurable local DNS
server**. It can't resolve `machine-name` → IP for you, and there's no setting
to assign hostnames. So the router itself won't solve this — but you don't need
it to. Options below, easiest first.

---

## Option 1 — mDNS / `.local` (recommended, zero config)

macOS, all Apple devices, Windows 10+, and any Linux box running `avahi`
advertise themselves as **`<name>.local`** over multicast DNS, peer-to-peer,
with no router involvement.

This host is already reachable as **`rehea.local`** — verified working:

```bash
curl "http://rehea.local:9900/geocode?lat=-33.8568&lon=151.2153"
```

- **Rename it:** System Settings → General → Sharing → "Local hostname",
  or from the terminal:
  ```bash
  sudo scutil --set LocalHostName geocode   # -> geocode.local
  ```
- **Works from:** Macs, iPhones/iPads, Windows, Linux-with-avahi, out of the box.
- **Caveat:** a few older Android versions don't resolve `.local`. If that
  affects you, use Option 3 or 4.

---

## Option 2 — DHCP IP reservation (stabilize the IP)

Doesn't give a *name*, but pins each machine to a fixed IP so an address you
hardcode never changes. Good foundation for Option 3.

Google Home app → **Wi‑Fi → Devices → (pick device) → Settings → "Reserved IP
address" → on.**

---

## Option 3 — `/etc/hosts` on each client (manual, fully reliable)

Combine with Option 2 so the IP is stable, then on each machine add a line to
`/etc/hosts` (Windows: `C:\Windows\System32\drivers\etc\hosts`):

```
192.168.86.57   geocode
```

Then:

```bash
curl "http://geocode:9900/geocode?lat=-33.8568&lon=151.2153"
```

- **Downside:** you maintain the file on every client that needs the name.

---

## Option 4 — Run a local DNS server (LAN-wide names, the "proper" fix)

Run **Pi-hole**, **AdGuard Home**, or **dnsmasq** on an always-on box, give it
local records (`geocode → 192.168.86.57`), then point clients at it:

Google Home app → **Wi‑Fi → Advanced networking → DNS → Custom**, set the
primary DNS to that server's IP.

Now every device on the network resolves `geocode` (or `geocode.lan`) with no
per-client setup. This is the only option that gives router-wide custom
hostnames — at the cost of running and maintaining that server.

---

## Recommendation

Since the host is a Mac, **use Option 1 (mDNS)** — it's already live as
`rehea.local`, costs nothing, and covers Mac / iOS / Windows / Linux clients.
Optionally rename it to something tidier like `geocode.local`. Only step up to
Option 4 if you need many named machines or have Android clients that choke on
`.local`.

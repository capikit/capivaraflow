# Firewall

Choose who may reach each address of your server, by where the visitor comes from: only the office, or everybody except some. You can try a rule before it refuses anybody, and see whom it refused.

## Open an address only to your office

A [domain](domains.md) is open to everyone until you say otherwise. This file limits one to a list of addresses:

```yaml
kind: addresses
name: office
cidrs: [203.0.113.7, 198.51.100.0/24]
hostnames: [home.example.org]
---
kind: domain
name: admin.example.com
to: admin
allow: [office]
```

The first part makes a list called `office`, with one address, a range of them, and the name of a place whose address changes. The second is the domain of a program called `admin`, which only the addresses of the list may open.

1. Save it as `office.yaml`, with your own addresses, and run `capi apply -f office.yaml`.
2. Open `https://admin.example.com` from the office. It opens as before.
3. Open it from another place, such as a phone off the Wi-Fi. It answers `Forbidden`.

On the screen, make the list in **Infrastructure** → **Addresses**. Then open the domain in **Domains**, choose **Edit** and write the name of the list in **Allowed visitors**.

> [!TIP]
> To know which address your office arrives with, open the domain from there and run `capi domain logs admin.example.com`. Each line has the visitor's address.

## Who enters

| On the domain | Who enters |
|---|---|
| Neither field | Everyone |
| `allow: [office]` | Only the addresses of the list |
| `deny: [198.51.100.9]` | Everyone except that address |
| Both | Who is allowed and not denied |

Each entry is an address, a range, or the name of a list of the workspace. When the list in `allow` is empty, nobody enters.

You cannot lock yourself out of capivaraflow this way. Its own pages are never covered, nor the port they answer on, so a wrong rule closes a site and not your way back to fix it.

## One rule for several addresses

A firewall is a rule of its own. It covers several domains, one path of a domain, or the ports that containers publish.

```yaml
kind: firewall
name: staff
domains: [admin.example.com, shop.example.com/reports]
allow: [office]
mode: observe
```

| Field | What it says | When left out |
|---|---|---|
| `domains` | Domains, or one path of a domain | None, if there are `containers` |
| `containers` | Containers whose published ports it covers | None, if there are `domains` |
| `allow`, `deny` | The same as on a domain | Everyone enters |
| `through` | Where the connection itself must come from, such as a proxy in front of the server | Anywhere |
| `mode` | `enforce` refuses, `observe` only takes note | `enforce` |

Without `domains` and `containers`, it covers every domain and published port of the workspace. When several rules cover the same address, the visitor has to pass them all, the one on the domain included.

A path has to be one of those in the `to` of the domain. To protect only `/reports` of the program `shop`, write it there as well: `to: {/: shop, /reports: shop}`. The rule covers that path and all that is under it, except what has a line of its own in `to`: name that one too. `capi domain show shop.example.com` says who may enter at each path.

## Try it before it refuses anybody

1. Apply the rule with `mode: observe`, as above, and leave it for a day or two while people work.
2. Run `capi infra firewall show staff`. It says how many visits it would refuse and, for the latest 20, the address, the time and the reason.
3. When somebody who should enter is there, add their address to the list.
4. Run `capi infra firewall edit staff --mode enforce`. From now on it refuses.

On the screen, open the firewall in **Firewalls**. Its page says **Only watching: it refuses nothing**, counts the visits it would refuse and shows the latest ones. To turn it on, choose **Edit** and change **Mode**.

## Lists that keep themselves up to date

A list takes addresses from three places, together if you want:

| Field | What goes in it |
|---|---|
| `cidrs` | Addresses and ranges that you type |
| `hostnames` | Names. capivaraflow finds out the address of each |
| `urls` | Pages with an address or a range on each line, as some services publish |

Names and pages are read again every hour, or every so many minutes as `refreshMin` says. When one does not answer, the list stays as it was and is tried again within 5 minutes. To read them now, run `capi infra addresses refresh office` or choose **Read again now**.

Rules use a list by its name, so a change in it reaches all of them.

## See who was refused

```bash
capi domain logs admin.example.com --status 403
capi infra firewall list
```

The first shows each refused visit, those that the program itself refused included. The second says how many each firewall refused since the server started. On the screen, the visits are on the domain's page, in **Access**, and the firewall's page has its counts and **The latest refusals**.

A visitor refused on a published port gets no answer, because the connection is closed. `capi container visits shop-db` shows those, and so does **Access** on the container's page.

## When it does not do what you expected

| What happens | What to do |
|---|---|
| The office is refused too | It arrives with another address, perhaps an IPv6 one. Find it in `capi domain logs` and add it |
| All visits come from the same address | There is a proxy in front of the server. Put its address in `trusted_proxies`, in the [settings of the server](configure.md#addresses-and-https) |
| `is not an address, a range or the name of an addresses list` | Make the list first, in the same workspace |
| `has no path /reports of its own` | Write the path in the `to` of the domain, with where it leads. It can go in the same file as the firewall |
| `names the path /reports of this domain` | A firewall is about the path you are taking out of the domain. Take it out of the firewall first, or change both in one file |
| **A domain or container it names is gone** | The rule protects nothing there. Correct the name or the path in the firewall |
| A list cannot be deleted | The message says who uses it. Take it out of there first |
| The site has to open to everyone again | `capi domain edit admin.example.com --set allow=null` |

> [!NOTE]
> These rules are for the visitors of domains and published ports. The rest of the server, such as SSH, needs the firewall of its own system. See [Keep it safe](safety.md).

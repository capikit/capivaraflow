# Addresses and HTTPS

Give a program or an app an address of its own, such as `shop.example.com`, with the certificate that makes browsers trust it. This page also shows how to split an address between programs, how to see who came, and what to do when it does not open.

## Your first address

The internet has to reach your server, and automatic certificates have to be on. [Install it](install.md#give-it-an-address-with-https) does this once, for all the domains you add later.

This file sends an address to the container `shop`, made in [Run a program](containers.md):

```yaml
kind: domain
name: shop.example.com
to: shop
```

1. Where you bought the domain, create a record of type `A` with the name `shop` and the address of your server, such as `203.0.113.10`. It tells browsers where to go.
2. Save the file as `domain.yaml` and run `capi apply -f domain.yaml`.
3. Run `capi domain show shop.example.com`. In a minute or two, every line ends with `ok` and `https://shop.example.com` opens.

On the screen, open **Infrastructure** → **Domains** and choose New domain. Write the name in **Domain**, pick the program or the app in **Goes to**, then choose **Review changes** and **Create**.

> [!TIP]
> On your own computer, names that end in `.localhost` need no record. With capivaraflow at `http://127.0.0.1:7731`, the domain `shop.localhost` opens at `http://shop.localhost:7731`.

## Where it leads

| To send | Write |
|---|---|
| Everything to a container | `to: shop` |
| Everything to an app | `to: app/quotes` |
| To another port of the container | `to: shop:9000` |
| Each path to a program | `to: {/: shop, /api: api}` |
| Every name under a domain | `name: "*.example.com"` |
| Nowhere yet, to keep the name | Leave `to` out |

When more than one path fits, the longest wins. A path that fits none answers "not found".

A path can also share its visits, to try a new version with a few people first, or arrive at the program without its first part:

```yaml part
to:
  /: {shop: 90, shop-next: 10}
  /api: {to: api, stripPath: true}
```

Here 10 of every 100 requests go to `shop-next`, and the container `api` receives `/api/orders` as `/orders`. Shares are between containers, from two to ten.

A domain cannot send visitors on to another domain. To answer at `www.example.com` too, create a second domain with the same `to`, and let the program choose the address it prefers.

## Certificates

A certificate is made when you save the domain, and renewed before it ends. Visitors who arrive by HTTP are sent to HTTPS. There are three ways to have one:

| Certificate | For | Where to turn it on |
|---|---|---|
| Automatic | A server the internet reaches | `acme` in the [settings of the server](configure.md) |
| Through a DNS service | A server at home, at the office or behind a VPN | **Settings** → **Server** → **Domain and HTTPS** |
| Your own | One you already have, or a name like `*.example.com` | `tls.cert_file` and `tls.key_file` in the settings |

The DNS service gives the server one name, such as `harbor-coffee.duckdns.org`. Its certificate also covers the names right under it, such as `shop.harbor-coffee.duckdns.org`.

The field `tls` of a domain is `auto` when you leave it out. `manual` uses your own certificate, and `off` keeps the domain on plain HTTP.

## Everyday tasks

| To | Command | On its page |
|---|---|---|
| See whether it works | `capi domain show shop.example.com` | **The path to it** |
| Send it somewhere else | `capi domain edit shop.example.com --to shop-next` | **Edit** |
| Ask it for a page | `capi domain check shop.example.com --path /menu` | **Check the address** |
| Delete it, with its record of visits | `capi domain delete shop.example.com` | **Actions** → **Delete** |

To choose who may open the address, see [Firewall](firewall.md). An app has its own choice of who opens it, in [Share an app](share-an-app.md).

## See who came

Every request is written down: when, from which address, what it asked for, the answer and how long it took. What comes after `?` in the address is left out. The records are kept for 14 days, unless the server's settings say otherwise.

On the domain's page, **Access** shows the last 24 hours in numbers and the list of requests, which you can filter. With commands:

```bash
capi domain logs shop.example.com --since 1h --status 5xx
capi domain usage --since 7d
```

The first shows the requests that failed in the last hour. The second sums up each domain of the workspace.

## A domain belongs to one workspace

The first workspace that uses a domain has every name under it. When Marketing uses `example.com`, Sales cannot create `shop.example.com`. Only the domain where the panel itself answers is shared, name by name.

## When it does not open

`capi domain check` asks the server itself, so it tests the program, not the record, the certificate or the firewall. `capi domain show` tells about those.

| What you see | What it means | What to do |
|---|---|---|
| `this server finds no DNS record for it` | The record is missing, or still on its way | Check it where you bought the domain. It can take some minutes |
| `the certificate is being made` | It was asked for a moment ago | Look again in a minute |
| `automatic HTTPS is not set up on this server` | Automatic certificates are off | [Turn them on](install.md#give-it-an-address-with-https) |
| `FAILED` in the HTTPS line | The proof that the name is yours failed | Check that the record leads here and that ports 80 and 443 are open. It tries again by itself |
| `HTTP 404` in the check | No path of the domain fits | Look at `to` |
| `HTTP 502`, or "is not answering" in the browser | The program is off, broken, or took over two minutes | `capi container show shop` |
| `HTTP 401` in the check of an app | Visitors have to sign in | Change [who opens it](share-an-app.md) |
| `Forbidden` in the browser | The visitor's address is refused | [Firewall](firewall.md) |

## Change the address of the panel

The panel, where you use capivaraflow, answers at a domain too. It is in the workspace **System**, which only administrators of the server see. To change it, make another and delete the old one:

```bash
capi use System
capi domain create panel.example.com --to panel
```

1. Create the record for the new name, as for any domain.
2. Open the new address and sign in.
3. Delete the old domain with `capi domain delete capivaraflow.example.com`.
4. Restart capivaraflow, so that the links it writes use the new address.

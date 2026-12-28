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

On the screen, open **Infrastructure** → **Domains** and choose **New domain**. Write the name in **Domain**, pick the program or the app in **Goes to**, then choose **Review changes** and **Create**.

> [!TIP]
> On your own computer, names that end in `.localhost` need no record. With capivaraflow at `http://127.0.0.1:7731`, the domain `shop.localhost` opens at `http://shop.localhost:7731`.

## Where it leads

| To send | Write |
|---|---|
| Everything to a container | `to: shop` |
| Everything to an app | `to: app/quotes` |
| To another port of the container | `to: shop:9000` |
| Each path to a container | `to: {/: shop, /api: api}` |
| Every name under a domain | `name: "*.example.com"` |
| On to another domain | `redirect: example.com`, instead of `to` |
| Nowhere yet, to keep the name | Leave `to` out. Visitors see "not found" |

When more than one path fits, the longest wins. An address that fits none answers "not found". An app also opens on a path, beside others: with `/menu: app/menu`, its page `prices` is at `/menu/prices`.

A path can also share its requests between two versions of a program, or reach the program without its first part:

```yaml part
to:
  /: {shop: 90, shop-next: 10}
  /api: {to: api, stripPath: true}
```

Here 10 of every 100 requests go to `shop-next`. The choice is made at each request, so one person may meet both versions. The container `api` receives `/api/orders` as `/orders`.

People also type `www.example.com`. Give that name a domain of its own, which sends them on to the plain one:

```yaml
kind: domain
name: www.example.com
redirect: example.com
```

They arrive at the page they asked for: `www.example.com/menu` goes to `example.com/menu`. This name needs a record and gets a certificate, like any other. On the screen, write `example.com` in **Redirect to** and leave **Goes to** as it is. Browsers remember the answer for a day, so a change of mind takes as long to reach who already came.

## Certificates

Each domain gets its certificate soon after you save it, and a new one before that one ends. Visitors who arrive by HTTP are sent to HTTPS. The certificate can come from three places:

| Certificate | For | Where to turn it on |
|---|---|---|
| Automatic | A server that the internet reaches | `acme.enabled`, in the [settings of the server](configure.md#addresses-and-https) |
| Through a DNS service | A server at home, at the office or behind a VPN | **Settings** → **Server** → **Domain and HTTPS** |
| Your own | A certificate you already have | `tls.cert_file` and `tls.key_file`, in the same settings |

The DNS service gives the server one name, such as `harbor-coffee.duckdns.org`. That certificate also covers the names right under it, such as `shop.harbor-coffee.duckdns.org`. A domain like `*.example.com` needs one of the last two, since automatic certificates are for one name each.

In a domain, `tls: off` keeps it on plain HTTP and `tls: manual` uses only your own certificate.

## Everyday tasks

| To | Command | On its page |
|---|---|---|
| See whether it works | `capi domain show shop.example.com` | **The path to it** |
| Send it somewhere else | `capi domain edit shop.example.com --to shop-next` | **Edit** |
| Ask it for a page | `capi domain check shop.example.com --path /menu` | **Check the address** |
| Delete it, with its record of visits | `capi domain delete shop.example.com` | **Actions** → **Delete** |

To choose who may open the address, see [Firewall](firewall.md). An app also has its own choice, in [Share an app](share-an-app.md).

## See who came

Every request is written down: when, from which address, what it asked for, the answer and how long it took. What comes after `?` is left out. The records are kept for 14 days, unless the server's settings say otherwise.

On the domain's page, **Access** shows the last 24 hours in numbers, and the list of requests:

![The page of an address, with its visits: when, what was asked for, how long it took and from where](../../internal/ui/web/static/guide/en/domain.webp)

With commands:

```bash
capi domain logs shop.example.com --since 1h --status 5xx
capi domain usage --since 7d
```

The first shows the requests that failed in the last hour. The second sums up each domain of the workspace.

## A domain belongs to one workspace

The first workspace that uses a domain has every name under it. When Marketing uses `example.com`, Sales cannot create `shop.example.com`. Only the domain where the panel itself answers is shared, name by name.

## When it does not open

`capi domain show` follows the way of a visitor, and marks where it breaks. `capi domain check` asks the program for a page from inside the server. It says nothing about the record, the certificate or the firewall.

| What you see | What it means | What to do |
|---|---|---|
| `this server finds no DNS record for it` | The record is missing, or still on its way | Check it where you bought the domain. It takes from minutes to a day |
| `the certificate is being made` | It was asked for a moment ago | Look again in a minute |
| `automatic HTTPS is not set up on this server` | Automatic certificates are off | [Turn them on](install.md#give-it-an-address-with-https) |
| `FAILED` in the HTTPS line | The certificate was refused, and the line says why | Check that the record leads here and that ports 80 and 443 are open. It tries again by itself |
| `HTTP 404` in the check | No path of the domain fits, or it leads nowhere yet | Correct `to` |
| `HTTP 308` in the check | The domain sends visitors on to another one | Check that one |
| `visitors go round in circles and never arrive` | The domain where it sends them sends them back | Correct `redirect` in one of the two |
| `HTTP 502`, or "is not answering" in the browser | The program is off or broken, or took more than two minutes | `capi container show shop` |
| `HTTP 401` in the check of an app | It asks visitors to sign in | Nothing, if it is for your team. Otherwise change [who opens it](share-an-app.md) |
| `Forbidden` in the browser | The visitor's address is refused | See [Firewall](firewall.md) |

## Change the address of the panel

The panel, where you use capivaraflow, also has a domain. It is in the workspace **System**, which only administrators of the server see. A domain cannot change its name, so make another and delete the old one:

1. Create the record for the new name, as for any domain.
2. Run `capi use System` and then `capi domain create panel.example.com --to panel`. On the screen, choose **The panel (capivaraflow's own pages)** in **Goes to**.
3. Open the new address and sign in.
4. Delete the old one with `capi domain delete capivaraflow.example.com`.

From then on, the links that capivaraflow writes use the new address. Other services that call your webhooks, and `capi` on each computer, need the new address too.

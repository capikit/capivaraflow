<div align="center">

<img src="docs/images/logo.png" width="140" alt="capivaraflow">

# capivaraflow

**Automations, small apps and infrastructure in one self-hosted binary, built with an AI assistant on a visual canvas.**

[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/capikit/capivaraflow)](https://github.com/capikit/capivaraflow/releases)
[![CI](https://github.com/capikit/capivaraflow/actions/workflows/ci.yml/badge.svg)](https://github.com/capikit/capivaraflow/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-single%20binary-00ADD8.svg)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-Linux-lightgrey.svg)](https://kernel.org/)

[English](#english) · [Português](#português) · [Español](#español)

![capivaraflow](docs/images/editor.png)

</div>

---

<a name="english"></a>

## 🇺🇸 English

> capivaraflow is in beta (v0.x): it works, it is tested, and things may still change before v1.

### Why it exists

A small team usually ends up with three tools for three kinds of work. One moves data
between services when something happens. Another shows that data to people: a dashboard,
a form, a list. A third keeps the servers and containers behind all of it running. Each
has its own login, its own way of storing secrets and its own bill, and the person who
set them up is the only one who knows how the pieces connect.

capivaraflow started as an attempt to put those three in one place that a single person can
run on a cheap server. It is one file: you copy it to a machine, start it, and get the
editor, the scheduler, the database for your own data and a container engine, with
nothing else to install.

The second idea came from watching AI assistants write automations. Asked to "show the
sales on a page", a model will happily generate a page of HTML inside a code step, and
nobody can maintain that. So the assistant in capivaraflow does not write programs. It
assembles workflows and screens from blocks that are already tested, on a canvas where
you see every step, and it runs what it built before telling you it is done. You can
always open a step and change it yourself.

### What you can do with it

- **Automations:** workflows that start on a schedule, a webhook, a form, a git push or a feed, with conditions, loops, approvals, AI steps and integrations (HTTP, e-mail, chat messages, SSH and more as installable modules; modules can also start workflows from a service's events).
- **Data:** tables for your own data, kept in a file apart from capivaraflow's database. Workflows write them, apps show them, CSV goes in and out.
- **Apps:** pages built from blocks (numbers, charts, tables, forms, buttons) bound to your tables and workflows, for your team or for anyone. The last versions stay, to look at and go back to.
- **Infrastructure:** containers kept running in one or more copies, with health checks and rolling updates (one can sleep when idle and wake on the next connection); domains with automatic HTTPS that say where an address leads (wildcards, `*.localhost`, a target for each path, traffic shared between versions, a log of every request) and who may come in (with address lists that keep themselves current); published ports for databases, scheduled jobs, volumes, secrets, image builds, network diagnostics, and commands over SSH. Templates start a database or a site from a name. When something does not work, `capi container show` draws the path to it, says where it stops, why, and what solves it. Everything runs on capivaraflow's own rootless container engine; Docker is not needed. A workflow can own its infrastructure: its steps declare it and publishing applies it, showing first what will change. A push to git can bring the YAML files of your programs along with their code, and a workflow applies them; see [docs/infrastructure.md](docs/infrastructure.md).
- **Projects and workspaces:** a project gathers the workflows, data, apps and infrastructure of one piece of work, and the panel shows one project or all of them. Workspaces keep teams or people fully apart.

![An app made of blocks, reading a table. No HTML was written.](docs/images/app.png)

*An app made of blocks, reading a table. No HTML was written.*

![The table behind it, filled by a workflow.](docs/images/data.png)

*The table behind it, filled by a workflow.*

![A workflow that declares its own infrastructure: a database, an API, a site and a nightly task.](docs/images/stack.png)

*A workflow that declares its own infrastructure: a database, an API, a site and a nightly task.*

![The API it started: its domain, who may come in, and its two copies.](docs/images/infra.png)

*The API it started: its domain, who may come in, and its two copies.*

### Install

You need a Linux server (amd64 or arm64). Pick **one** of the two commands below.

**On the server** (with systemd): installs the binary and runs capivaraflow as a service.

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sudo sh -s -- --server
```

**Only the command line**, on your own machine: installs `capi` to manage servers from there. Nothing runs in the background, no service is created.

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sh
```

On the server, everything lives in `/opt/capivaraflow`: the binary, `config.yaml`, the secrets file and the
data. The service runs as its own unprivileged user, and the master key that encrypts
your saved credentials is created once and kept encrypted by systemd. Open
`http://127.0.0.1:7731` (through an SSH tunnel, or after giving the server a domain in
Settings) to create the first administrator.

#### A server with its own domain (ports 80 and 443)

By default capivaraflow answers only inside the machine, on `127.0.0.1:7731`, and the
service runs as a user that may not open ports below 1024. To serve a domain from the
internet, directly or behind a proxy such as a CDN, it has to answer on 80 (HTTP, also
used to get certificates) and 443 (HTTPS). Install it with `--public-ports`:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sudo sh -s -- --server --public-ports
```

`--public-ports` grants the service only the right to open those low ports
(`CAP_NET_BIND_SERVICE`); it still runs as its own user, without root or sudo. Then set
`https_addr: ":443"`, `http_addr: ":80"`, `public_host` and `acme` in
`/opt/capivaraflow/config.yaml` (see `deploy/config.example.yaml`; behind a proxy, also
its addresses in `trusted_proxies`) and run `sudo capi local restart`. With public
ports set, domains answer only there and port 7731 is left for the panel alone
(`routes.own_port`).

A server that only your own network reaches needs the same right to open the free name
you set in *Settings → Server → Domain and HTTPS*. On a server already installed, run
`sudo capi local install --public-ports` once; later installs and updates keep it.
`uninstall --purge` removes it with everything else, so after a clean reinstall pass
`--public-ports` again.

#### Managing the service

```bash
sudo capi local install            # what --server does; run it again to upgrade
sudo capi local start|stop|restart
capi local status                  # the service, and whether the API answers
capi local logs -f
sudo capi local uninstall          # --purge also deletes data, settings and the key
```

New versions show up in Settings for the administrator, who approves the update, or lets the server install them by itself on a schedule (every day, on chosen days, weekly…). A backup is taken first, and if the new version does not start the previous one comes back.

A server started by a regular user (`capi local run`, no service) keeps everything in `~/.capivaraflow` instead; `--data-dir` or `CAPIVARAFLOW_DATA_DIR` choose another folder.

#### From source

Go and [bun](https://bun.sh) are needed.

```bash
make build                                                   # web interface, then dist/capi
export CAPIVARAFLOW_MASTER_KEY=$(./dist/capi local keygen)  # throwaway key: fine for a first look only
./dist/capi local run                                     # http://127.0.0.1:7731
```

### An example

Ask the assistant for it in plain words, draw it on the canvas, or keep it as a file in git. The assistant opens from the round button in the corner of every screen and knows what is open there: in an app, "this app" is that one. From any screen it builds workflows, tables and apps, tests them, and says what the tests showed and what is left for you.

The example as a file:

```yaml
workflow: New order from the website
description: Saves each order and warns the team about large ones

steps:
  - name: Order received
    type: trigger.webhook
    with: { path: orders, method: POST }

  - name: Save in Orders
    type: table.insert
    with: { table: orders }

  - name: Large order?
    type: core.if
    with: { condition: "{{ $json.total > 80 }}" }
    next:
      true: Tell the team
      false: end

  - name: Tell the team
    type: email.send
    connection: Team mailbox
    with:
      to: team@example.com
      subject: Large order
      text: "{{ $json.customer }} spent ${{ $json.total }}"
```

### From the terminal

Everything the interface does goes through the REST API, so it is also a command:

```bash
capi login https://capivaraflow.example.com  # opens the browser; saves the server as a context
capi status                                  # your servers and workspaces; * is where commands act
capi use Marketing                           # another workspace, without signing in again
capi workflow
capi apply -f order.yaml --publish
capi workflow run "New order from the website"
capi workflow execution logs <execution>
capi export "New order from the website" > order.yaml
capi explain workflow       # the file format; "explain types" lists every step
capi container list         # infrastructure: container, domain, job, volume, secret (others: capi infra <kind>)
```

### From AI agents

AI coding agents can drive capivaraflow through its MCP endpoint, `https://<server>/mcp`. Give an agent only that address: it signs in through your browser, where you choose the workspace it may use and whether it may only read, and its key shows in Settings, ready to revoke. An API key made by hand works too. See [docs/mcp.md](docs/mcp.md).

### How it is built

- **Backend:** Go, one static binary: REST API, interface, scheduler and workers. The assistant and the workers' computing steps can each run in a process of their own, started and restarted by the server (`roles` in `config.yaml`).
- **Interface:** SvelteKit, Tailwind CSS and shadcn-svelte, embedded in the binary. English, Portuguese and Spanish.
- **Database:** SQLite by default; Postgres or MySQL/MariaDB if you prefer.
- **AI:** hosted model services, any endpoint that speaks the common chat API, or models running on your own machine. You bring the provider; without one, everything except the assistant still works.
- **Rooms:** ask several AI agents at once, each with its own model and role, next to the people of the workspace; they answer independently, comment on each other's proposals, and only an approved task runs.
- **Secrets:** encrypted in the database with a master key that capivaraflow never writes to disk.

### Documentation

Start at [docs/README.md](docs/README.md). The rules for contributors and AI coding agents are in [AGENTS.md](AGENTS.md), and what comes next is in [docs/roadmap.md](docs/roadmap.md). To report a security problem or check a release's signature, see [SECURITY.md](SECURITY.md).

### License

[Apache License 2.0](LICENSE).

---

<a name="português"></a>

## 🇧🇷 Português

**Automações, pequenos apps e infraestrutura em um único binário que você hospeda, montados com um assistente de IA em um canvas visual.**

> O capivaraflow está em beta (v0.x): funciona, é testado, e ainda pode mudar antes da v1.

### Por que ele existe

Uma equipe pequena costuma acabar com três ferramentas para três tipos de trabalho. Uma
move dados entre serviços quando algo acontece. Outra mostra esses dados para as
pessoas: um painel, um formulário, uma lista. A terceira mantém de pé os servidores e
containers por trás de tudo. Cada uma tem seu login, seu jeito de guardar senhas e sua
fatura, e quem configurou é a única pessoa que sabe como as peças se ligam.

O capivaraflow começou como uma tentativa de juntar as três em um lugar que uma pessoa só
consiga manter em um servidor barato. Ele é um arquivo: você copia para a máquina,
inicia, e tem o editor, o agendador, o banco para os seus dados e um motor de
containers, sem instalar mais nada.

A segunda ideia veio de observar assistentes de IA escrevendo automações. Peça "mostre
as vendas em uma página" e o modelo gera, sem hesitar, uma página de HTML dentro de um
passo de código, que ninguém consegue manter. Por isso o assistente do capivaraflow não
escreve programas. Ele monta fluxos e telas com blocos já testados, em um canvas onde
você vê cada passo, e executa o que montou antes de dizer que terminou. Você sempre
pode abrir um passo e mudar por conta própria.

### O que dá para fazer

- **Automações:** fluxos que começam por agendamento, webhook, formulário, push no git ou feed, com condições, laços, aprovações, passos de IA e integrações (HTTP, e-mail, mensagens de chat, SSH e outras como módulos instaláveis; os módulos também podem iniciar fluxos a partir dos eventos de um serviço).
- **Dados:** tabelas para os seus dados, em um arquivo separado do banco do capivaraflow. Os fluxos gravam, os apps mostram, e CSV entra e sai.
- **Apps:** páginas feitas de blocos (números, gráficos, tabelas, formulários, botões) ligados às suas tabelas e fluxos, para a equipe ou para qualquer pessoa. As últimas versões ficam guardadas, para ver e voltar a uma delas.
- **Infraestrutura:** contêineres mantidos no ar em uma ou mais cópias, com verificação de saúde e atualização gradual (um contêiner pode dormir quando ocioso e acordar na próxima conexão); domínios com HTTPS automático que dizem para onde um endereço leva (curingas, `*.localhost`, um destino para cada caminho, tráfego dividido entre versões, o registro de cada acesso) e quem pode entrar (com listas de endereços que se mantêm atualizadas); portas publicadas para bancos de dados, jobs agendados, volumes, segredos, build de imagens, diagnósticos de rede e comandos por SSH. Modelos sobem um banco ou um site a partir de um nome. Quando algo não funciona, `capi container show` desenha o caminho até ele, diz onde para, por quê e o que resolve. Tudo roda no motor de contêineres próprio do capivaraflow, sem root; o Docker não é necessário. Um fluxo pode ser dono da sua infraestrutura: os passos a declaram e publicar a aplica, mostrando antes o que vai mudar. Um push no git pode trazer os arquivos YAML dos seus programas junto com o código, e um fluxo os aplica; veja [docs/infrastructure.md](docs/infrastructure.md).
- **Projetos e workspaces:** um projeto reúne os fluxos, dados, apps e infraestrutura de um trabalho, e o painel mostra um projeto ou todos. Os workspaces mantêm equipes ou pessoas totalmente separadas.

![Um app feito de blocos, lendo uma tabela. Nenhum HTML foi escrito.](docs/images/app.png)

*Um app feito de blocos, lendo uma tabela. Nenhum HTML foi escrito.*

![A tabela por trás dele, preenchida por um fluxo.](docs/images/data.png)

*A tabela por trás dele, preenchida por um fluxo.*

![Um fluxo que declara a própria infraestrutura: um banco de dados, uma API, um site e uma tarefa noturna.](docs/images/stack.png)

*Um fluxo que declara a própria infraestrutura: um banco de dados, uma API, um site e uma tarefa noturna.*

![A API que ele subiu: o domínio, quem pode entrar e as duas cópias.](docs/images/infra.png)

*A API que ele subiu: o domínio, quem pode entrar e as duas cópias.*

### Instalação

Você precisa de um servidor Linux (amd64 ou arm64). Escolha **um** dos dois comandos abaixo.

**No servidor** (com systemd): instala o binário e deixa o capivaraflow rodando como serviço.

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sudo sh -s -- --server
```

**Só a linha de comando**, na sua máquina: instala o `capi` para gerenciar servidores de lá. Nada fica rodando em segundo plano e nenhum serviço é criado.

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sh
```

No servidor, tudo fica em `/opt/capivaraflow`: o binário, o `config.yaml`, o arquivo de segredos e os
dados. O serviço roda com um usuário próprio sem privilégios, e a chave mestra que cifra
as credenciais salvas é criada uma vez e guardada cifrada pelo systemd. Abra
`http://127.0.0.1:7731` (por um túnel SSH, ou depois de dar um domínio ao servidor em
Configurações) para criar o primeiro administrador.

#### Um servidor com domínio próprio (portas 80 e 443)

Por padrão o capivaraflow só responde dentro da máquina, em `127.0.0.1:7731`, e o serviço
roda com um usuário que não pode abrir portas abaixo de 1024. Para atender um domínio pela
internet, direto ou atrás de um proxy como uma CDN, ele precisa responder na 80 (HTTP,
usada também para obter certificados) e na 443 (HTTPS). Instale com `--public-ports`:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sudo sh -s -- --server --public-ports
```

O `--public-ports` dá ao serviço só o direito de abrir essas portas baixas
(`CAP_NET_BIND_SERVICE`); ele continua rodando com o usuário próprio, sem root nem sudo.
Depois preencha `https_addr: ":443"`, `http_addr: ":80"`, `public_host` e `acme` em
`/opt/capivaraflow/config.yaml` (veja `deploy/config.example.yaml`; atrás de um proxy,
também os endereços dele em `trusted_proxies`) e rode `sudo capi local restart`. Com as
portas públicas definidas, os domínios respondem só nelas e a porta 7731 fica só para o
painel (`routes.own_port`).

Um servidor que só a sua rede alcança precisa do mesmo direito para abrir o nome gratuito
que você define em *Configurações → Servidor → Domínio e HTTPS*. Num servidor já
instalado, rode `sudo capi local install --public-ports` uma vez; as instalações e
atualizações seguintes mantêm a permissão. O `uninstall --purge` apaga ela junto com todo o
resto, então numa reinstalação limpa passe o `--public-ports` de novo.

#### Gerenciando o serviço

```bash
sudo capi local install            # what --server does; run it again to upgrade
sudo capi local start|stop|restart
capi local status                  # the service, and whether the API answers
capi local logs -f
sudo capi local uninstall          # --purge also deletes data, settings and the key
```

Novas versões aparecem em Configurações para o administrador, que aprova a atualização, ou deixa o servidor instalá-las sozinho num horário (todo dia, em dias escolhidos, toda semana…). Um backup é feito antes, e se a versão nova não subir a anterior volta.

Um servidor iniciado por um usuário comum (`capi local run`, sem serviço) guarda tudo em `~/.capivaraflow`; `--data-dir` ou `CAPIVARAFLOW_DATA_DIR` escolhem outra pasta.

#### A partir do código

É preciso ter Go e [bun](https://bun.sh).

```bash
make build                                                   # web interface, then dist/capi
export CAPIVARAFLOW_MASTER_KEY=$(./dist/capi local keygen)  # throwaway key: fine for a first look only
./dist/capi local run                                     # http://127.0.0.1:7731
```

### Um exemplo

Peça ao assistente com palavras simples, desenhe no canvas, ou guarde como arquivo no git. O assistente abre pelo botão redondo no canto de toda tela e sabe o que está aberto ali: num app, "este app" é aquele. De qualquer tela ele monta fluxos, tabelas e apps, testa, e diz o que os testes mostraram e o que falta você fazer.

O exemplo como arquivo:

```yaml
workflow: New order from the website
description: Saves each order and warns the team about large ones

steps:
  - name: Order received
    type: trigger.webhook
    with: { path: orders, method: POST }

  - name: Save in Orders
    type: table.insert
    with: { table: orders }

  - name: Large order?
    type: core.if
    with: { condition: "{{ $json.total > 80 }}" }
    next:
      true: Tell the team
      false: end

  - name: Tell the team
    type: email.send
    connection: Team mailbox
    with:
      to: team@example.com
      subject: Large order
      text: "{{ $json.customer }} spent ${{ $json.total }}"
```

### Pelo terminal

Tudo o que a interface faz passa pela API REST, então também é um comando:

```bash
capi login https://capivaraflow.example.com  # abre o navegador; guarda o servidor como um contexto
capi status                                  # os seus servidores e workspaces; * é onde os comandos agem
capi use Marketing                           # outro workspace, sem entrar de novo
capi workflow
capi apply -f order.yaml --publish
capi workflow run "New order from the website"
capi workflow execution logs <execution>
capi export "New order from the website" > order.yaml
capi explain workflow       # the file format; "explain types" lists every step
capi container list         # infrastructure: container, domain, job, volume, secret (others: capi infra <kind>)
```

### Por agentes de IA

Agentes de IA para programação controlam o capivaraflow pelo endpoint MCP, `https://<servidor>/mcp`. Dê ao agente só esse endereço: ele entra pelo seu navegador, onde você escolhe o workspace que ele pode usar e se ele pode só ler, e a chave dele aparece em Configurações, pronta para revogar. Uma chave de API criada à mão também funciona. Veja [docs/mcp.md](docs/mcp.md).

### Como é feito

- **Backend:** Go, um binário estático: API REST, interface, agendador e workers. O assistente e os passos de cálculo dos workers podem rodar cada um em um processo próprio, iniciado e reiniciado pelo servidor (`roles` no `config.yaml`).
- **Interface:** SvelteKit, Tailwind CSS e shadcn-svelte, embutida no binário. Inglês, português e espanhol.
- **Banco:** SQLite por padrão; Postgres ou MySQL/MariaDB se preferir.
- **IA:** serviços de modelos na nuvem, qualquer endpoint que fale a API de chat comum, ou modelos rodando na sua máquina. O provedor é seu; sem nenhum, tudo funciona, menos o assistente.
- **Salas:** pergunte a vários agentes de IA ao mesmo tempo, cada um com seu modelo e papel, junto com as pessoas do workspace; eles respondem de forma independente, comentam as propostas uns dos outros, e só uma tarefa aprovada é executada.
- **Segredos:** cifrados no banco com uma chave mestra que o capivaraflow nunca grava em disco.

### Documentação

Comece por [docs/README.md](docs/README.md) (em inglês). As regras para quem contribui e para agentes de IA estão em [AGENTS.md](AGENTS.md), e o que vem a seguir em [docs/roadmap.md](docs/roadmap.md). Para avisar sobre um problema de segurança ou conferir a assinatura de uma versão, veja [SECURITY.md](SECURITY.md).

### Licença

[Apache License 2.0](LICENSE).

---

<a name="español"></a>

## 🇪🇸 Español

**Automatizaciones, pequeñas apps e infraestructura en un único binario que alojas tú, montadas con un asistente de IA sobre un lienzo visual.**

> capivaraflow está en beta (v0.x): funciona, está probado, y aún puede cambiar antes de la v1.

### Por qué existe

Un equipo pequeño suele acabar con tres herramientas para tres tipos de trabajo. Una
mueve datos entre servicios cuando ocurre algo. Otra muestra esos datos a las personas:
un panel, un formulario, una lista. La tercera mantiene en pie los servidores y
contenedores que hay detrás. Cada una tiene su inicio de sesión, su forma de guardar
contraseñas y su factura, y quien las configuró es la única persona que sabe cómo se
conectan las piezas.

capivaraflow empezó como un intento de reunir las tres en un lugar que una sola persona pueda
mantener en un servidor barato. Es un archivo: lo copias a la máquina, lo inicias, y
tienes el editor, el planificador, la base para tus datos y un motor de contenedores,
sin instalar nada más.

La segunda idea surgió al ver a los asistentes de IA escribir automatizaciones. Pide
"muestra las ventas en una página" y el modelo genera sin dudar una página de HTML
dentro de un paso de código, que nadie puede mantener. Por eso el asistente de capivaraflow
no escribe programas. Monta flujos y pantallas con bloques ya probados, en un lienzo
donde ves cada paso, y ejecuta lo que montó antes de decir que terminó. Siempre puedes
abrir un paso y cambiarlo tú.

### Qué puedes hacer

- **Automatizaciones:** flujos que empiezan por horario, webhook, formulario, push en git o feed, con condiciones, bucles, aprobaciones, pasos de IA e integraciones (HTTP, correo, mensajes de chat, SSH y más como módulos instalables; los módulos también pueden iniciar flujos a partir de los eventos de un servicio).
- **Datos:** tablas para tus datos, en un archivo aparte de la base de capivaraflow. Los flujos las escriben, las apps las muestran, y el CSV entra y sale.
- **Apps:** páginas hechas de bloques (números, gráficos, tablas, formularios, botones) unidos a tus tablas y flujos, para el equipo o para cualquiera. Las últimas versiones se guardan, para verlas y volver a una de ellas.
- **Infraestructura:** contenedores mantenidos en marcha en una o más copias, con comprobaciones de salud y actualización gradual (un contenedor puede dormir cuando está inactivo y despertar con la siguiente conexión); dominios con HTTPS automático que dicen adónde lleva una dirección (comodines, `*.localhost`, un destino para cada ruta, tráfico repartido entre versiones, el registro de cada acceso) y quién puede entrar (con listas de direcciones que se mantienen al día); puertos publicados para bases de datos, jobs programados, volúmenes, secretos, construcción de imágenes, diagnósticos de red y comandos por SSH. Las plantillas ponen en marcha una base de datos o un sitio a partir de un nombre. Cuando algo no funciona, `capi container show` dibuja el camino hasta él, dice dónde se corta, por qué y qué lo soluciona. Todo corre en el motor de contenedores propio de capivaraflow, sin root; no se necesita Docker. Un flujo puede ser dueño de su infraestructura: sus pasos la declaran y publicarlo la aplica, mostrando antes lo que va a cambiar. Un push a git puede traer los archivos YAML de tus programas junto con su código, y un flujo los aplica; consulta [docs/infrastructure.md](docs/infrastructure.md).
- **Proyectos y espacios de trabajo:** un proyecto reúne los flujos, datos, apps e infraestructura de un trabajo, y el panel muestra un proyecto o todos. Los espacios de trabajo mantienen equipos o personas totalmente separados.

![Una app hecha de bloques que lee una tabla. No se escribió HTML.](docs/images/app.png)

*Una app hecha de bloques que lee una tabla. No se escribió HTML.*

![La tabla que hay detrás, rellenada por un flujo.](docs/images/data.png)

*La tabla que hay detrás, rellenada por un flujo.*

![Un flujo que declara su propia infraestructura: una base de datos, una API, un sitio y una tarea nocturna.](docs/images/stack.png)

*Un flujo que declara su propia infraestructura: una base de datos, una API, un sitio y una tarea nocturna.*

![La API que puso en marcha: su dominio, quién puede entrar y sus dos copias.](docs/images/infra.png)

*La API que puso en marcha: su dominio, quién puede entrar y sus dos copias.*

### Instalación

Necesitas un servidor Linux (amd64 o arm64). Elige **uno** de los dos comandos de abajo.

**En el servidor** (con systemd): instala el binario y deja capivaraflow corriendo como servicio.

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sudo sh -s -- --server
```

**Solo la línea de comandos**, en tu máquina: instala `capi` para gestionar servidores desde ahí. No queda nada corriendo en segundo plano ni se crea ningún servicio.

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sh
```

En el servidor, todo queda en `/opt/capivaraflow`: el binario, `config.yaml`, el archivo de secretos y los
datos. El servicio corre con un usuario propio sin privilegios, y la clave maestra que
cifra las credenciales guardadas se crea una vez y systemd la guarda cifrada. Abre
`http://127.0.0.1:7731` (por un túnel SSH, o tras dar un dominio al servidor en
Configuración) para crear el primer administrador.

#### Un servidor con dominio propio (puertos 80 y 443)

Por defecto capivaraflow solo responde dentro de la máquina, en `127.0.0.1:7731`, y el
servicio corre con un usuario que no puede abrir puertos por debajo de 1024. Para servir un
dominio desde internet, directo o detrás de un proxy como una CDN, tiene que responder en
el 80 (HTTP, usado también para obtener certificados) y el 443 (HTTPS). Instálalo con
`--public-ports`:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capivaraflow/main/deploy/install.sh | sudo sh -s -- --server --public-ports
```

`--public-ports` da al servicio solo el derecho de abrir esos puertos bajos
(`CAP_NET_BIND_SERVICE`); sigue corriendo con su propio usuario, sin root ni sudo. Después
rellena `https_addr: ":443"`, `http_addr: ":80"`, `public_host` y `acme` en
`/opt/capivaraflow/config.yaml` (mira `deploy/config.example.yaml`; detrás de un proxy,
también sus direcciones en `trusted_proxies`) y ejecuta `sudo capi local restart`. Con
los puertos públicos definidos, los dominios responden solo en ellos y el puerto 7731 queda
solo para el panel (`routes.own_port`).

Un servidor al que solo llega tu red necesita el mismo derecho para abrir el nombre
gratuito que defines en *Configuración → Servidor → Dominio y HTTPS*. En un servidor ya
instalado, ejecuta `sudo capi local install --public-ports` una vez; las instalaciones y
actualizaciones siguientes lo mantienen. `uninstall --purge` lo borra junto con todo lo
demás, así que en una reinstalación limpia pasa `--public-ports` otra vez.

#### Gestionar el servicio

```bash
sudo capi local install            # what --server does; run it again to upgrade
sudo capi local start|stop|restart
capi local status                  # the service, and whether the API answers
capi local logs -f
sudo capi local uninstall          # --purge also deletes data, settings and the key
```

Las versiones nuevas aparecen en Configuración para el administrador, que aprueba la actualización, o deja que el servidor las instale solo en un horario (cada día, en días elegidos, cada semana…). Antes se hace una copia de seguridad, y si la versión nueva no arranca vuelve la anterior.

Un servidor iniciado por un usuario normal (`capi local run`, sin servicio) guarda todo en `~/.capivaraflow`; `--data-dir` o `CAPIVARAFLOW_DATA_DIR` eligen otra carpeta.

#### Desde el código

Hacen falta Go y [bun](https://bun.sh).

```bash
make build                                                   # web interface, then dist/capi
export CAPIVARAFLOW_MASTER_KEY=$(./dist/capi local keygen)  # throwaway key: fine for a first look only
./dist/capi local run                                     # http://127.0.0.1:7731
```

### Un ejemplo

Pídeselo al asistente con palabras sencillas, dibújalo en el lienzo, o guárdalo como archivo en git. El asistente se abre con el botón redondo en la esquina de cada pantalla y sabe qué está abierto allí: en una app, "esta app" es esa. Desde cualquier pantalla crea flujos, tablas y apps, los prueba, y dice qué mostraron las pruebas y qué te queda por hacer.

El ejemplo como archivo:

```yaml
workflow: New order from the website
description: Saves each order and warns the team about large ones

steps:
  - name: Order received
    type: trigger.webhook
    with: { path: orders, method: POST }

  - name: Save in Orders
    type: table.insert
    with: { table: orders }

  - name: Large order?
    type: core.if
    with: { condition: "{{ $json.total > 80 }}" }
    next:
      true: Tell the team
      false: end

  - name: Tell the team
    type: email.send
    connection: Team mailbox
    with:
      to: team@example.com
      subject: Large order
      text: "{{ $json.customer }} spent ${{ $json.total }}"
```

### Desde la terminal

Todo lo que hace la interfaz pasa por la API REST, así que también es un comando:

```bash
capi login https://capivaraflow.example.com  # abre el navegador; guarda el servidor como un contexto
capi status                                  # tus servidores y espacios de trabajo; * es donde actúan los comandos
capi use Marketing                           # otro espacio de trabajo, sin volver a iniciar sesión
capi workflow
capi apply -f order.yaml --publish
capi workflow run "New order from the website"
capi workflow execution logs <execution>
capi export "New order from the website" > order.yaml
capi explain workflow       # the file format; "explain types" lists every step
capi container list         # infrastructure: container, domain, job, volume, secret (others: capi infra <kind>)
```

### Desde agentes de IA

Los agentes de IA para programación controlan capivaraflow por su endpoint MCP, `https://<servidor>/mcp`. Dale al agente solo esa dirección: inicia sesión por tu navegador, donde eliges el espacio de trabajo que puede usar y si solo puede leer, y su clave aparece en Configuración, lista para revocar. Una clave de API creada a mano también sirve. Consulta [docs/mcp.md](docs/mcp.md).

### Cómo está hecho

- **Backend:** Go, un binario estático: API REST, interfaz, planificador y workers. El asistente y los pasos de cálculo de los workers pueden correr cada uno en un proceso propio, iniciado y reiniciado por el servidor (`roles` en `config.yaml`).
- **Interfaz:** SvelteKit, Tailwind CSS y shadcn-svelte, integrada en el binario. Inglés, portugués y español.
- **Base de datos:** SQLite por defecto; Postgres o MySQL/MariaDB si lo prefieres.
- **IA:** servicios de modelos en la nube, cualquier endpoint que hable la API de chat común, o modelos en tu propia máquina. El proveedor lo pones tú; sin ninguno, todo funciona salvo el asistente.
- **Salas:** pregunta a varios agentes de IA a la vez, cada uno con su modelo y su papel, junto a las personas del espacio; responden de forma independiente, comentan las propuestas de los demás, y solo se ejecuta una tarea aprobada.
- **Secretos:** cifrados en la base con una clave maestra que capivaraflow nunca escribe en disco.

### Documentación

Empieza por [docs/README.md](docs/README.md) (en inglés). Las reglas para quien contribuye y para agentes de IA están en [AGENTS.md](AGENTS.md), y lo que viene después en [docs/roadmap.md](docs/roadmap.md). Para avisar de un problema de seguridad o comprobar la firma de una versión, consulta [SECURITY.md](SECURITY.md).

### Licencia

[Apache License 2.0](LICENSE).

<p align="center">
  <img src="internal/ui/web/static/icon-192.png" width="96" alt="llmflow">
</p>

<h1 align="center">llmflow</h1>

<p align="center">Automatizaciones, pequeñas apps e infraestructura en un único binario que alojas tú, montadas con un asistente de IA sobre un lienzo visual.</p>

<p align="center">[English](README.md) | [Português (Brasil)](README.pt-BR.md) | [Español](README.es.md)</p>

![Un flujo en el lienzo: cada tarjeta dice lo que hace el paso.](docs/images/editor.png)

> llmflow está en beta (v0.x): funciona, está probado, y aún puede cambiar antes de la v1.

## Por qué existe

Un equipo pequeño suele acabar con tres herramientas para tres tipos de trabajo. Una
mueve datos entre servicios cuando ocurre algo. Otra muestra esos datos a las personas:
un panel, un formulario, una lista. La tercera mantiene en pie los servidores y
contenedores que hay detrás. Cada una tiene su inicio de sesión, su forma de guardar
contraseñas y su factura, y quien las configuró es la única persona que sabe cómo se
conectan las piezas.

llmflow empezó como un intento de reunir las tres en un lugar que una sola persona pueda
mantener en un servidor barato. Es un archivo: lo copias a la máquina, lo inicias, y
tienes el editor, el planificador, la base para tus datos y un motor de contenedores,
sin Docker y sin instalar nada más.

La segunda idea surgió al ver a los asistentes de IA escribir automatizaciones. Pide
"muestra las ventas en una página" y el modelo genera sin dudar una página de HTML
dentro de un paso de código, que nadie puede mantener. Por eso el asistente de llmflow
no escribe programas. Monta flujos y pantallas con bloques ya probados, en un lienzo
donde ves cada paso, y ejecuta lo que montó antes de decir que terminó. Siempre puedes
abrir un paso y cambiarlo tú.

## Qué puedes hacer

- **Automatizaciones:** flujos que empiezan por horario, webhook, formulario, push en git o feed, con condiciones, bucles, aprobaciones, pasos de IA e integraciones (HTTP, correo, Slack, Telegram, SSH y más como módulos instalables).
- **Datos:** tablas para tus datos, en un archivo aparte de la base de llmflow. Los flujos las escriben, las apps las muestran, y el CSV entra y sale.
- **Apps:** páginas hechas de bloques (números, gráficos, tablas, formularios, botones) unidos a tus tablas y flujos, para el equipo o para cualquiera.
- **Infraestructura:** aplicaciones mantenidas en marcha con comprobaciones de salud y actualización gradual, rutas con HTTPS automático, tareas programadas y volúmenes, sobre un motor de contenedores integrado.

![Una app hecha de bloques que lee una tabla. No se escribió HTML.](docs/images/app.png)

*Una app hecha de bloques que lee una tabla. No se escribió HTML.*

![La tabla que hay detrás, rellenada por un flujo.](docs/images/data.png)

*La tabla que hay detrás, rellenada por un flujo.*

## Instalación

Necesitas un servidor Linux (amd64 o arm64). En un servidor con systemd:

```bash
# on a server: the binary plus a systemd service
curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/llmflow/main/deploy/install.sh | sudo sh -s -- --server

# on your own machine: only the binary, to manage servers with llmflow ctl
curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/llmflow/main/deploy/install.sh | sh
```

Todo queda en `/opt/llmflow`: el binario, `config.yaml`, el archivo de secretos y los
datos. El servicio corre con un usuario propio sin privilegios, y la clave maestra que
cifra las credenciales guardadas se crea una vez y systemd la guarda cifrada. Abre
`http://127.0.0.1:7731` (por un túnel SSH, o tras dar un dominio al servidor en
Configuración) para crear el primer administrador.

### Gestionar el servicio

```bash
sudo llmflow service install            # what --server does; run it again to upgrade
sudo llmflow service start|stop|restart
llmflow service status                  # the service, and whether the API answers
llmflow service logs -f
sudo llmflow service uninstall          # --purge also deletes data, settings and the key
```

Las versiones nuevas aparecen en Configuración para el administrador, que aprueba la actualización. Antes se hace una copia de seguridad, y si la versión nueva no arranca vuelve la anterior.

### Desde el código

Hacen falta Go y [bun](https://bun.sh).

```bash
make build                                  # web interface, then dist/llmflow
export LLMFLOW_MASTER_KEY=$(./dist/llmflow keygen)   # throwaway key: fine for a first look only
./dist/llmflow serve                        # http://127.0.0.1:7731
```

## Un ejemplo

Pídeselo al asistente con palabras sencillas, dibújalo en el lienzo, o guárdalo como archivo en git:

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
    type: slack.webhook
    connection: Team Slack
    with: { text: "Large order: {{ $json.customer }} spent ${{ $json.total }}" }
```

## Desde la terminal

Todo lo que hace la interfaz pasa por la API REST, así que también es un comando:

```bash
llmflow ctl login https://llmflow.example.com   # opens the browser; not needed on the server itself
llmflow ctl list workflows
llmflow ctl apply -f order.yaml --publish
llmflow ctl run "New order from the website"
llmflow ctl logs <execution>
llmflow ctl export "New order from the website" > order.yaml
llmflow ctl explain workflow                    # the file format; "explain types" lists every step
```

## Desde agentes de IA

Agentes como Claude Code, Codex y OpenCode controlan llmflow por su endpoint MCP, `https://<servidor>/mcp`, con una clave de API que puede ser de solo lectura. Consulta [docs/mcp.md](docs/mcp.md).

## Cómo está hecho

- **Backend:** Go, un binario estático: API REST, interfaz, planificador y workers.
- **Interfaz:** SvelteKit, Tailwind CSS y shadcn-svelte, integrada en el binario. Inglés, portugués y español.
- **Base de datos:** SQLite por defecto; Postgres o MySQL/MariaDB si lo prefieres.
- **IA:** Claude, endpoints compatibles con OpenAI, Ollama y otros. El proveedor lo pones tú; sin ninguno, todo funciona salvo el asistente.
- **Secretos:** cifrados en la base con una clave maestra que llmflow nunca escribe en disco.

## Documentación

Empieza por [docs/README.md](docs/README.md) (en inglés). Las reglas para quien contribuye y para agentes de IA están en [AGENTS.md](AGENTS.md), y lo que viene después en [docs/roadmap.md](docs/roadmap.md).

## Licencia

[Apache License 2.0](LICENSE).

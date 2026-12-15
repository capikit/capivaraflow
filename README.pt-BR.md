<p align="center">
  <img src="internal/ui/web/static/icon-192.png" width="96" alt="llmflow">
</p>

<h1 align="center">llmflow</h1>

<p align="center">Automações, pequenos apps e infraestrutura em um único binário que você hospeda, montados com um assistente de IA em um canvas visual.</p>

<p align="center">[English](README.md) | [Português (Brasil)](README.pt-BR.md) | [Español](README.es.md)</p>

![Um fluxo no canvas: cada cartão diz o que o passo faz.](docs/images/editor.png)

> O llmflow está em beta (v0.x): funciona, é testado, e ainda pode mudar antes da v1.

## Por que ele existe

Uma equipe pequena costuma acabar com três ferramentas para três tipos de trabalho. Uma
move dados entre serviços quando algo acontece. Outra mostra esses dados para as
pessoas: um painel, um formulário, uma lista. A terceira mantém de pé os servidores e
containers por trás de tudo. Cada uma tem seu login, seu jeito de guardar senhas e sua
fatura, e quem configurou é a única pessoa que sabe como as peças se ligam.

O llmflow começou como uma tentativa de juntar as três em um lugar que uma pessoa só
consiga manter em um servidor barato. Ele é um arquivo: você copia para a máquina,
inicia, e tem o editor, o agendador, o banco para os seus dados e um motor de
containers, sem Docker e sem instalar mais nada.

A segunda ideia veio de observar assistentes de IA escrevendo automações. Peça "mostre
as vendas em uma página" e o modelo gera, sem hesitar, uma página de HTML dentro de um
passo de código, que ninguém consegue manter. Por isso o assistente do llmflow não
escreve programas. Ele monta fluxos e telas com blocos já testados, em um canvas onde
você vê cada passo, e executa o que montou antes de dizer que terminou. Você sempre
pode abrir um passo e mudar por conta própria.

## O que dá para fazer

- **Automações:** fluxos que começam por agendamento, webhook, formulário, push no git ou feed, com condições, laços, aprovações, passos de IA e integrações (HTTP, e-mail, Slack, Telegram, SSH e outras como módulos instaláveis).
- **Dados:** tabelas para os seus dados, em um arquivo separado do banco do llmflow. Os fluxos gravam, os apps mostram, e CSV entra e sai.
- **Apps:** páginas feitas de blocos (números, gráficos, tabelas, formulários, botões) ligados às suas tabelas e fluxos, para a equipe ou para qualquer pessoa.
- **Infraestrutura:** aplicações mantidas no ar com verificação de saúde e atualização gradual, rotas com HTTPS automático, tarefas agendadas e volumes, em um motor de containers embutido.

![Um app feito de blocos, lendo uma tabela. Nenhum HTML foi escrito.](docs/images/app.png)

*Um app feito de blocos, lendo uma tabela. Nenhum HTML foi escrito.*

![A tabela por trás dele, preenchida por um fluxo.](docs/images/data.png)

*A tabela por trás dele, preenchida por um fluxo.*

## Instalação

Você precisa de um servidor Linux (amd64 ou arm64). Em um servidor com systemd:

```bash
# on a server: the binary plus a systemd service
curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/llmflow/main/deploy/install.sh | sudo sh -s -- --server

# on your own machine: only the binary, to manage servers with llmflow ctl
curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/llmflow/main/deploy/install.sh | sh
```

Tudo fica em `/opt/llmflow`: o binário, o `config.yaml`, o arquivo de segredos e os
dados. O serviço roda com um usuário próprio sem privilégios, e a chave mestra que cifra
as credenciais salvas é criada uma vez e guardada cifrada pelo systemd. Abra
`http://127.0.0.1:7731` (por um túnel SSH, ou depois de dar um domínio ao servidor em
Configurações) para criar o primeiro administrador.

### Gerenciando o serviço

```bash
sudo llmflow service install            # what --server does; run it again to upgrade
sudo llmflow service start|stop|restart
llmflow service status                  # the service, and whether the API answers
llmflow service logs -f
sudo llmflow service uninstall          # --purge also deletes data, settings and the key
```

Novas versões aparecem em Configurações para o administrador, que aprova a atualização. Um backup é feito antes, e se a versão nova não subir a anterior volta.

### A partir do código

É preciso ter Go e [bun](https://bun.sh).

```bash
make build                                  # web interface, then dist/llmflow
export LLMFLOW_MASTER_KEY=$(./dist/llmflow keygen)   # throwaway key: fine for a first look only
./dist/llmflow serve                        # http://127.0.0.1:7731
```

## Um exemplo

Peça ao assistente com palavras simples, desenhe no canvas, ou guarde como arquivo no git:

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

## Pelo terminal

Tudo o que a interface faz passa pela API REST, então também é um comando:

```bash
llmflow ctl login https://llmflow.example.com   # opens the browser; not needed on the server itself
llmflow ctl list workflows
llmflow ctl apply -f order.yaml --publish
llmflow ctl run "New order from the website"
llmflow ctl logs <execution>
llmflow ctl export "New order from the website" > order.yaml
llmflow ctl explain workflow                    # the file format; "explain types" lists every step
```

## Por agentes de IA

Agentes como Claude Code, Codex e OpenCode controlam o llmflow pelo endpoint MCP, `https://<servidor>/mcp`, com uma chave de API que pode ser somente leitura. Veja [docs/mcp.md](docs/mcp.md).

## Como é feito

- **Backend:** Go, um binário estático: API REST, interface, agendador e workers.
- **Interface:** SvelteKit, Tailwind CSS e shadcn-svelte, embutida no binário. Inglês, português e espanhol.
- **Banco:** SQLite por padrão; Postgres ou MySQL/MariaDB se preferir.
- **IA:** Claude, endpoints compatíveis com OpenAI, Ollama e outros. O provedor é seu; sem nenhum, tudo funciona, menos o assistente.
- **Segredos:** cifrados no banco com uma chave mestra que o llmflow nunca grava em disco.

## Documentação

Comece por [docs/README.md](docs/README.md) (em inglês). As regras para quem contribui e para agentes de IA estão em [AGENTS.md](AGENTS.md), e o que vem a seguir em [docs/roadmap.md](docs/roadmap.md).

## Licença

[Apache License 2.0](LICENSE).

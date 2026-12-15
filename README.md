# llmflow

Plataforma de automação de processos e infraestrutura com fluxos visuais construídos por IA.
Você conversa com o modelo, ele monta o fluxo no canvas, testa e corrige, e o fluxo publicado
roda sozinho (cron, webhooks, eventos).

- **Backend:** Go (binário único: API REST + UI + scheduler + workers)
- **Frontend:** SvelteKit + Tailwind CSS + shadcn-svelte + Svelte Flow
- **Banco:** SQLite (padrão), Postgres ou MySQL/MariaDB

> Em desenvolvimento ativo. Visão e arquitetura em [docs/](docs/README.md); regras para agentes
> de IA em [AGENTS.md](AGENTS.md).

## Rodando

```bash
go build -o dist/llmflow .
./dist/llmflow keygen          # gera a chave mestra; guarde num gerenciador de senhas
export LLMFLOW_MASTER_KEY=...  # a chave gerada acima
./dist/llmflow                 # http://127.0.0.1:7731
```

Os dados ficam em `data/llmflow.db` (SQLite). As senhas e tokens das conexões são
cifrados no banco; a **chave mestra** que os protege nunca é gravada em disco pelo
llmflow: vem só de `LLMFLOW_MASTER_KEY` (ou de um arquivo indicado por
`LLMFLOW_MASTER_KEY_FILE`, para secrets do Docker/Kubernetes). Sem ela o servidor não
sobe. Para trocar a chave: `llmflow rotate-master-key` (veja `--help`).

### Instalando num servidor (serviço do sistema)

```bash
curl -fsSL https://raw.githubusercontent.com/iagobragadasilva/llmflow/main/deploy/install.sh | sudo bash
# opções: ... | sudo bash -s -- --address 0.0.0.0 --port 7731 --docker
# de um checkout: make build && sudo ./deploy/install.sh
```

Tudo fica em `/opt/llmflow`: o binário em `bin/` (o comando `llmflow` entra no PATH), as configurações em `config.yaml`, os segredos em `llmflow.env` e os dados em `data/`. O serviço roda como o usuário de sistema
`llmflow` num serviço systemd e a chave mestra é gerada e cifrada com `systemd-creds`.
Pode rodar de novo à vontade: só muda o que mudou, mantém dados e chave. Novas versões
aparecem para o administrador no app, que aprova a atualização em Configurações.
`--uninstall` remove o serviço (`--purge` apaga tudo). Detalhes em [docs/development.md](docs/development.md#installing-as-a-service).

### Pelo terminal (`llmflow ctl`)

```bash
llmflow ctl login https://llmflow.exemplo.com            # abre o navegador; no próprio servidor nem precisa
llmflow ctl list workflows
llmflow ctl run "Cotações em reais"
llmflow ctl export "Cotações em reais" > cotacoes.yaml   # workflow como arquivo, para o git
llmflow ctl apply -f cotacoes.yaml --publish
llmflow ctl explain workflow                              # o formato do arquivo
```

Detalhes em [docs/cli.md](docs/cli.md).

### Por agentes de IA (MCP)

Agentes como Claude Code, Codex e OpenCode controlam o llmflow pelo endpoint MCP
`https://<servidor>/mcp`, com uma chave de API com acesso "Agentes de IA (MCP)" (pode ser
somente leitura). Veja [docs/mcp.md](docs/mcp.md).

Configuração por flags, variáveis `LLMFLOW_*` ou `llmflow.yaml` (veja
[llmflow.example.yaml](llmflow.example.yaml)). `llmflow config init` cria o arquivo comentado para preencher, `llmflow config validate` aponta erros de digitação e `llmflow config show` mostra os valores efetivos.

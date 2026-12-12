# llmflow

Plataforma de automação de processos e infraestrutura com fluxos visuais construídos por IA.
Você conversa com o modelo, ele monta o fluxo no canvas, testa e corrige, e o fluxo publicado
roda sozinho (cron, webhooks, eventos).

- **Backend:** Go (binário único: API REST + UI + scheduler + workers)
- **Frontend:** SvelteKit + Tailwind CSS + shadcn-svelte + Svelte Flow
- **Banco:** SQLite (padrão), Postgres ou MySQL/MariaDB

> Em fase de design. Veja [docs/DESIGN.md](docs/DESIGN.md).

## Rodando

```bash
go build -o dist/llmflow . && ./dist/llmflow        # http://127.0.0.1:7731
```

Configuração por flags, variáveis `LLMFLOW_*` ou `llmflow.yaml` (veja
[llmflow.example.yaml](llmflow.example.yaml)); `llmflow config` mostra os valores efetivos.

# Bosun documentation

| Guide | What it covers |
| --- | --- |
| [setup.md](setup.md) | Installing Bosun into a cluster: secrets, Helm values, webhook, security guidance |
| [github-app.md](github-app.md) | Creating and wiring the GitHub App used for production installs |
| [bridgectl.md](bridgectl.md) | Choosing and pinning the bridgectl version the reviewer runs |
| [cost-comparison.md](cost-comparison.md) | Measuring review usage, current pricing, and Bosun costs against Copilot |
| [effectiveness-evaluation.md](effectiveness-evaluation.md) | Reproducing the local effectiveness baseline and understanding metric limits |
| [local-development.md](local-development.md) | bridgectl and env-secrets setup, Kind cluster, local reviews, reviewing from inside Claude Code or Codex, and the fast iteration loop |
| [self-hosted-digitalocean.md](self-hosted-digitalocean.md) | Running the GitHub App on a single-node DigitalOcean cluster, with monthly costs |
| [self-hosted-local-tunnel.md](self-hosted-local-tunnel.md) | Running the GitHub App against Kind on your own machine, through Cloudflare Tunnel, tunnelto, or ngrok |
| [releasing.md](releasing.md) | Cutting a release, required secrets, and recovering a failed one |

Start with the [README](../README.md) for the overview and install paths.

The [source audit](../reports/bosun-audit-report.md), [final engineering assessment](../reports/bosun-final-evaluation.md), [executive summary](../reports/bosun-executive-summary.md), [six-week roadmap](../reports/bosun-six-week-roadmap.md), [decision register](../reports/bosun-decision-register.md) and [weekly metrics baseline](../reports/bosun-weekly-metrics-baseline.json) close the 7 November–6 December 2026 observation window. The [reproduction guide](effectiveness-evaluation.md) documents restricted source handling and analysis commands.

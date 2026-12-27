# Armarito

Armarito is a lightweight, self-hosted kitchen companion inspired by [Grocy](https://github.com/grocy/grocy). It helps you keep track of what is in your pantry, fridge, and freezer, avoid food waste, understand your grocery spending, plan weekly meals, and build shopping lists—all from one fast, small program.

## What You Can Do

- **Track Your Pantry & Freshness**: See what you have on hand, where it is stored, when it needs to be used, and what is running low. Opening a jar can shorten its shelf life or move it to the fridge automatically, and moving items to or from the freezer updates their dates for you.
- **Analyze Spending & Food Waste**: Review grocery expenses over time, food waste rates and wasted value, live pantry valuation, unit price changes, most-used ingredients, and cooking activity on the built-in **Analytics** page (`/analytics`).
- **Scan Barcodes on Any Device**: Use your phone camera (including iOS Safari and Firefox via a built-in zero-dependency 1D decoder for EAN-13, UPC-A, EAN-8, UPC-E, and Code 128) or a handheld scanner to quickly add groceries, check off used items, look up unknown barcodes on OpenFoodFacts, or print your own kitchen labels.
- **Shop Offline in the Store**: Keep multiple shopping lists, auto-fill items that are running low, switch to a large-button In-Store Mode that keeps your screen awake and works even without cell reception, and move checked items straight into your pantry when you get home.
- **Cook From What You Have**: Store recipes (including sub-recipes like sauces), see which dishes you can make right now, prioritize ingredients that need to be used soon, scale servings on the fly in Cook Mode, and deduct ingredients in one tap—with easy Undo if you make a mistake.
- **Plan Meals & Sync Your Calendar**: Map out daily or weekly meals, add missing ingredients to your shopping list in one click, and subscribe to your kitchen calendar from Apple Calendar, Google Calendar, or Home Assistant.
- **Connect AI Assistants & Apps**: Includes a clean REST API (`/api/v1`) and a built-in Model Context Protocol server (`/mcp` or stdio) so compatible AI tools can answer "What can I cook tonight?", inspect analytics, check expiring items, or update your shopping list.
- **Bring Your Data From Grocy**: Import your existing `grocy.db` kitchen items, stock, shopping lists, recipes, and meal plans with a single command.

## Quick Start

### Run in a Container

Armarito ships with a tiny, self-contained multi-architecture container image (~15 MB, `linux/amd64` and `linux/arm64`) that runs as a non-root user and stores all data in `/data`:

```bash
docker run --rm -it --read-only --cap-drop=ALL --security-opt=no-new-privileges \
  -p 127.0.0.1:8080:8080 -v armarito_data:/data \
  ghcr.io/damiapoquet/armarito:latest serve --demo
```

You can also start it with `docker compose up -d` or `podman compose up -d` using [compose.yaml](compose.yaml), or build the image locally from source with `make image`.

### Download a Pre-built Binary

Static Linux binaries (`linux/amd64` and `linux/arm64`) with SHA-256 checksums are published on the [GitHub Releases](https://github.com/DamiaPoquet/armarito/releases) page:

```bash
./armarito serve --demo --addr 127.0.0.1:8080
```

Then open [http://127.0.0.1:8080](http://127.0.0.1:8080).

- When started with `--demo` on a new database, Armarito loads sample groceries, historical analytics, recipes, and a demo account (`admin` / `armarito-demo`).
- Without `--demo`, visit the app in your browser to create your household account.

### Build From Source

Requires Go and a C compiler (CGO is used for embedded SQLite with FTS5):

```bash
make build
./bin/armarito serve --demo --addr 127.0.0.1:8080
```

Or install directly with `go install`:

```bash
CGO_ENABLED=1 go install -tags "sqlite_fts5 sqlite_foreign_keys sqlite_json" \
  github.com/DamiaPoquet/armarito/cmd/armarito@latest
```

### Run in Home Assistant

This repository is also a ready-to-use **Home Assistant App repository** (`repository.yaml` and [armarito/config.yaml](armarito/config.yaml)):

1. In Home Assistant, go to **Settings > Apps > App store**, open the top-right menu, and select **Repositories**.
2. Paste `https://github.com/DamiaPoquet/armarito` and click **Add**.
3. Install **Armarito**, turn on **Show in sidebar**, and click **Start**.

Armarito opens right inside Home Assistant's sidebar with automatic sign-in, reads settings from Home Assistant's **Configuration** tab, and stores all data in `/data` so it is included in your Home Assistant backups. See [armarito/DOCS.md](armarito/DOCS.md) for details, and build the Home Assistant image locally with `make ha-image`.

### Import From Grocy

Preview what will be imported first (without changing anything):

```bash
./bin/armarito import-grocy --source /path/to/grocy.db --dry-run
```

Then run the import:

```bash
./bin/armarito import-grocy --source /path/to/grocy.db --target ./data/armarito.db
```

### Connect an AI Assistant

1. **Over HTTP**: Create an access key in **Settings**, then point your assistant at `http://your-host:8080/mcp` using that key as a Bearer token.
2. **Locally on your computer**: Point your assistant at the command:
   ```bash
   /path/to/armarito mcp --db /path/to/armarito.db
   ```

## Common Commands

```bash
make build     # Build the armarito program
make test      # Run the Go race test suite and 1D barcode JS tests
make vet       # Run Go static analysis
make image     # Build the minimal standalone container image locally
make ha-image  # Build the Home Assistant App container image locally
```

### Optional Browser Regression Tests

An optional Playwright suite ([tests/kitchen.cjs](tests/kitchen.cjs)) exercises end-to-end kitchen workflows against an isolated temporary demo database:

```bash
make build
TOOLS_DIR=$(mktemp -d)
npm install --prefix "$TOOLS_DIR" playwright
"$TOOLS_DIR/node_modules/.bin/playwright" install chromium webkit
NODE_PATH="$TOOLS_DIR/node_modules" node tests/kitchen.cjs
```

## Security & License

- Security vulnerability reporting instructions are in [SECURITY.md](SECURITY.md).
- Armarito is licensed under the [MIT License](LICENSE).

# Armarito for Home Assistant

Armarito is a lightweight kitchen companion that helps you track what is in your pantry, fridge, and freezer, review grocery spending and food waste analytics, plan meals, scan barcodes on any phone, and check off shopping lists.

## Getting Started

1. Click **Install** and wait a moment for the app to download.
2. Turn on **Show in sidebar** if you want quick access from Home Assistant's left menu.
3. Click **Start**, then click **Open Web UI**.
4. You are signed in automatically through your Home Assistant account—no second password is needed.

All of your pantry items, recipes, shopping lists, and uploaded photos are stored in Home Assistant's app data folder (`/data`), so they are automatically included in your regular Home Assistant backups.

## Configuration

You can adjust these settings on the **Configuration** tab before or after starting the app:

- **Language** (default: `auto`): Interface language (`auto` follows your browser language, or choose `en` for English or `es` for Español).
- **Currency** (default: `USD`): Currency label used when entering or viewing grocery prices (such as `USD`, `EUR`, or `GBP`).
- **Energy unit** (default: `kcal`): Choose `kcal` or `kJ` for recipe and meal plan nutrition totals.
- **Use-soon warning (days)** (default: `5`): Number of days ahead of a best-before date to highlight food that should be used soon.
- **Load sample kitchen data** (default: `false`): Turn this on before the first start if you want to explore Armarito with sample groceries and recipes. It only runs when your database is empty.
- **Direct access sign-in** (default: `local`): Controls whether direct browser access on port `8080` requires an Armarito account. Sidebar access inside Home Assistant always uses your Home Assistant sign-in automatically.

## Optional Direct Access (Calendar, Mobile, and AI Assistants)

By default, Armarito is only reachable inside Home Assistant's sidebar. If you also want to connect outside apps—such as Apple Calendar, Google Calendar, an AI assistant (via `/mcp`), or your phone browser directly—open the **Configuration** tab, scroll to **Network**, and enter a host port (such as `8080`) next to `8080/tcp`.

- **Kitchen Calendar**: Open **Calendar** inside Armarito to copy your personal `.ics` calendar link.
- **API & AI Assistants**: Open **Settings** inside Armarito, create a new **Access Key**, and use that key with `http://<your-home-assistant-ip>:8080/api/v1` or `http://<your-home-assistant-ip>:8080/mcp`.

## Support

Report bugs or request features on the [Armarito GitHub repository](https://github.com/DamiaPoquet/armarito).

# Themes

Drop any `.css` file into `themes/` (or `themes/private/`, which is gitignored)
and refresh the browser — no restart or rebuild needed.

Every theme supports **both light and dark modes** so the top-bar light/dark
toggle (`data-theme="light" | "dark"`) works everywhere.

## File format

A theme's ID comes from its filename (lowercase letters, digits, `-`, `_`).
Optional header comments set the display name and swatch colors:

```css
/* name: My Theme */
/* light: #f6f1e6 */
/* dark: #181512 */

:root[data-style="my-theme"] {
  --paper: #f6f1e6;
  --surface: #ece5d5;
  --surface-2: #e2d9c5;
  --ink: #1e1b16;
  --muted: #665d50;
  --hair: #d7ceba;
  --accent: #9e2a2b;

  --heading-font: var(--sans);
  --prose-font: Georgia, serif;
  --prose-measure: 37rem;
  --prose-size: 1.12rem;
  --prose-line: 1.75;
  --prose-gap: 1.3rem;
}

:root[data-style="my-theme"][data-theme="dark"] {
  --paper: #181512;
  --surface: #221e19;
  --surface-2: #2c2721;
  --ink: #eee7da;
  --muted: #a69c8d;
  --hair: #352f28;
  --accent: #e88a7d;
}
```

## Available tokens

- **Colors:** `--paper`, `--surface`, `--surface-2`, `--ink`, `--muted`, `--hair`, `--accent`, `--live`, `--focus`
- **Typography & reading layout:** `--heading-font`, `--prose-font`, `--prose-size`, `--prose-line`, `--prose-measure`, `--prose-gap`, `--serif`, `--sans`
- **Shape & elevation:** `--radius`, `--radius-sm`, `--pill`, `--shadow`, `--shadow-lg`

You can also add scoped CSS rules (drop caps, monospace bylines, tighter headers,
etc.) using `:root[data-style="<id>"] ...`.

Set `gateway.default_theme` in `settings.yaml` to choose the default for new
browsers/devices.

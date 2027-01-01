# The page's kit

Our own components for the robot's web page.

- `kit.css`: every look, in `@layer components` on the app.css colors. Variants are data attributes (`data-variant`,
  `data-size`), so a utility class on the same element still wins (`w-full`, `mt-4`, `text-destructive`).
- Plain elements with a class: `hb-btn`, `hb-tile` (in `hb-tiles`), `hb-chip`, `hb-badge`, `hb-dot` (`data-tone`), `hb-note`,
  `hb-card` (+ `-head`, `-title`, `-desc`, `-action`, `-body`, `-foot`), `hb-input`, `hb-label`, `hb-sep`.
- `Choices`: one of a few, all in sight (`size="sm"` beside a name).
- `locked` on `Switch`, `Choices` and `Slider`: shown but not to be changed here, still readable. `disabled` = not now.
- Svelte parts on bits-ui (focus, keyboard, portals): `Dialog`, `Menu`, `Slider`, `Switch`, and `Toaster`
  (svelte-sonner).
- `Icon.svelte` + `icons.ts` are written by `H_BetterBotIcons/H_MakeIcons.py`, never by hand. Which icon goes where:
  `H_BetterBotIcons/usage-map.md`.

```ts
import { Dialog, Switch, Icon } from '$lib/kit';
```

Tests rely on the ARIA roles bits-ui gives (`dialog`, `menu`, `switch`, `slider`), on `aria-pressed`, `data-testid` and
`[data-sonner-toast]`; keep them when changing a part.

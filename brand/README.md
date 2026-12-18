# capivaraflow's mascot

One capybara stands for capivaraflow everywhere: the mark in the top bar, the browser tab,
the app icon, the README, the sign-in panel, the assistant, empty states and errors. This
folder is its model. Every picture of it the product shows is made from the files here,
so they all look like the same character.

![The mascot's poses on dark and light](reference.webp)

## The character

- **A young capybara drawn as a sticker**: caramel fur with soft shading and visible fur
  strokes, a dark navy outline of even weight around the whole figure, no background.
- **The head**: a long, blunt, boxy snout in a darker brown, the nostril near its front,
  and the **mouth inside the lower snout, under the nostril**, a small gentle smile;
  never on the cheek. Small dark eyes above the snout, two small round ears.
- **The body**: round and sitting, short arms with three-toed paws, big hind feet in
  front. Calm and friendly, never aggressive.
- **Colours**: caramel fur, dark brown snout, navy outline. Props use the product's
  colours: sky blue (the assistant, the `--agent` light), orange, rose and violet (the
  layers). **No green.**
- **No text** in a picture, no letters, no watermark.

## The poses

| File | Pose | Where |
|---|---|---|
| `mascot/head.webp` | the head alone, in profile facing right | **the mark**: top bar, browser tab, app icon, README |
| `mascot/thinking.webp` | sitting, paw on the chin, a sky-blue sparkle | the empty assistant chat |
| `mascot/waving.webp` | sitting, waving | the sign-in panel and welcomes |
| `mascot/working.webp` | holding a small flow of blocks | the neutral pose |
| `mascot/oops.webp` | a drop of sweat, two cable ends that do not meet | errors |
| `mascot/sleeping.webp` | lying down asleep, "z" | nothing here yet |

The masters are 1024 px squares, lossless WebP with a transparent background, the figure
centred and touching the edges of its box.

## Adding or changing a picture

1. **Ask for the art** (it is generated, never drawn here as SVG). Give the generator
   `reference.webp` and the description above, ask for the same character in the new pose
   or scene, on a plain white background, as a sticker.
2. **Cut it out**: `python3 brand/tools/cut.py generated.png brand/mascot/<pose>.webp`
   (add `--gaps` when white shows between a paw and the body; leave it off when the
   picture has white shapes of its own, like icons or check marks).
3. **Use it**: a new pose goes in `POSES` of `brand/tools/build.py` and in
   `Mascot.svelte`. Then `python3 brand/tools/build.py` makes every file the product
   shows: the poses in `internal/ui/web/src/lib/assets`, the mark (`logo.png`), the tab
   icon (`favicon.svg`), the app icons in `internal/ui/web/static`, `docs/images/logo.png`
   and `reference.webp`. Never edit those files by hand.
4. **Review it** with the checklist in
   [docs/frontend.md](../docs/frontend.md#reviewing-pictures): full size and the smallest
   size it is shown at, on dark and on light, the mouth in the snout, a clean edge. Show
   the owner before it merges.

The tools need Python 3 and Pillow.

# Animated characters

The step `media.animate` ("Animate characters") draws flat 2D characters, props and
backgrounds from **drawing files**, moves them on a timeline timed by the speech, and
encodes the frames into an MP4 in a volume. The drawings are workspace files (YAML or
JSON in the step's volume), so a character is data, not code: an assistant can write one,
and the same file serves any number of videos.

Code: `internal/media/puppet` (format, renderer, timeline; pure Go, no I/O) and
`internal/nodes/native/media_animate.go` (the step: files, worker pool, ffmpeg).

## How a video is made

1. The step reads the cast (`{"name": "path/to/drawing.yaml"}`), the audio, the word
   timings and the scenes, and checks everything: an unknown pose, channel, word number or
   file is an error that says what is wrong and what exists.
2. Loudness per frame (smoothed so nothing moves frame by frame) and one mouth shape per
   frame come from `internal/media/align` (`Loudness`, `Visemes`). Without word timings,
   the step times the `text` parameter against the audio with `align.Words`.
3. Frames are drawn by a bounded pool of goroutines (`workers`, default every processor up
   to 8), each with its own canvas, into a temporary folder of the volume as JPEG files.
4. `internal/media/compose` plans the encoding with the frames as the picture
   (`Plan.Frames`): voice, looped music, sound cues (`Plan.Sounds`), karaoke captions timed
   by the words (`Scene.Words`, cut at punctuation with `Plan.Phrases`, shrunk to one line
   when long), texts with their own times (`Plan.Texts`) and a header. The same ffmpeg
   container as `media.video` runs it. The temporary folder is removed afterwards.

A 1080×1920 frame with a character and a three-plane background takes about 40–90 ms on
one core (including the JPEG), so a 13-second video draws in about 20 s on two cores.

The renderer uses `golang.org/x/image/vector` (BSD-3-Clause) for antialiased coverage.
Curves are flattened in `raster.go`; strokes are built as a union of segment quads,
round joins and round caps wound the same way (the rasterizer merges them without
seams); clips, blurs and gradients go through an alpha mask. Texts use the captions'
typeface (`compose.Font`) through `golang.org/x/image/font/sfnt`. Images are drawn with
`golang.org/x/image/draw` (bilinear).

## Learning what a character can do

Run the step with `mode: describe`, or run the workflow as a check run: the result holds,
per cast member,

```json
{"poses": ["neutral", "point"], "expressions": ["happy"], "channels": {"turn": 0, "look.x": 0},
 "variants": {"handR": ["fist", "point", "open"]}, "visemes": "mouth",
 "signals": ["time", "talk", "nod", "breath", "sway", "blink", "squash"], "size": [700, 1200]}
```

so beats are planned only with names the drawing has.

## The drawing format

Coordinates are drawing units with y pointing down. A character's origin is usually
between its feet (an actor's `x`, `y` place that point); a background's origin is the
top-left corner of the frame at zoom 1 (1080×1920 in portrait).

```yaml
size: [700, 1200]            # informative
lineWidth: 9                 # default stroke width
outline: out                 # default colour of line outlines
palette: { out: "#2B1D1A", skin: "#B87852" }   # names usable as colours
channels:                    # numbers the timeline drives, with their rest values
  armR: 10                   # degrees
  smile: 0.6
  look.x: 0
derived:                     # formulas computed every frame, in order
  fx: turn * 26
parts:                       # drawn in this order, later on top
  - id: torso
    pivot: [0, -230]         # where the part's origin sits in its parent
    shapes: [...]
  - id: armR_up
    parent: torso
    pivot: [138, -318]
    angle: -armR             # degrees, clockwise on screen
  - id: mouth
    parent: head
    variants:                # shapes swapped by name
      X: [...]
      D: [...]
poses:                       # named channel values and variant picks
  point: { armR: 106, handR: point }
  cheer: { armR: 149 + 6 * sin(time * 4.5) }
expressions:
  happy: { smile: 0.9 }
visemes: { part: mouth }     # that part's variants are the mouth shapes
```

### Parts

| Field | Meaning |
|---|---|
| `id` | unique name |
| `parent` | another part; the part moves with it (any order in the file, no loops) |
| `pivot` | `[x, y]` in the parent's units: the part's origin and the centre it turns and scales about |
| `offset` | `[x, y]` added to the pivot (for animated moves) |
| `angle` | degrees, positive turns clockwise on screen |
| `scale` | a number or `[sx, sy]` |
| `opacity` | 0..1, multiplied down the tree |
| `clip` | another part: this part is drawn only inside that part's shapes |
| `shapes` | always drawn |
| `variants` | name → shapes, one drawn at a time (poses pick them; the mouth part follows speech) |
| `default` | the variant at rest (the first one otherwise) |

A part's transform is `parent · translate(pivot + offset) · rotate(angle) · scale`, and its
shapes are in its own units. A part without shapes is a bone.

### Shapes

Every shape is one of:

| Shape | Form |
|---|---|
| `path` | SVG path data (`M L H V C S Q T A Z`, absolute or relative) |
| `circle` | `[cx, cy, r]` |
| `ellipse` | `[cx, cy, rx, ry]` |
| `rect` | `[x, y, width, height]`, with `radius: r` or `[rx, ry]` |
| `line` | points `[[x, y], ...]`, `closed: true` for a loop. A point `[x, y, part]` is in another part's units, so a limb drawn through three bones has no seam at the joints |
| `text` | the text, with `at: [x, y]` (baseline), `size`, `align: left|center|right` |
| `group` | a list of shapes, with an optional `clip` (a list of shapes they are drawn inside) |

and takes:

| Field | Meaning |
|---|---|
| `fill` | a colour or a gradient `{from: [x, y], to: [x, y], colors: [...]}` |
| `stroke`, `width` | outline colour and width (round caps and joins). On a `line`, `color` is the same as `stroke` |
| `outline`, `outlineColor` | on a `line`: a border of that width on each side, under it (limbs) |
| `opacity` | 0..1; a shape at 0 is skipped |
| `rotate`, `origin` | turns the shape alone, about `origin` |
| `blur` | softens a fill (shadows) |

Colours are `#RGB`, `#RRGGBB`, `#RRGGBBAA`, a palette name, or `none`. Paths fill with the
non-zero rule; a fill closes every sub-path, a stroke follows them as written.

### Numbers and formulas

Any number may be a formula: `+ - * /`, parentheses, the functions `sin cos abs sqrt floor
min max step mod clamp lerp`, `pi`, and names: the drawing's channels, its derived values
and the timeline's signals. In path data a formula goes in braces:
`"M -46 {-4 * smile} Q 0 {26 * smile} 46 {-4 * smile}"`. In YAML, quote a formula that has
a comma inside `[ ]` (`["mod(time, 160)", 0]`), since commas split flow lists.

Signals, set by the timeline for every frame:

| Signal | Value |
|---|---|
| `time` | seconds from the start of the video |
| `talk` | smoothed loudness of the speech, 0..1, while the actor speaks (0 otherwise) |
| `nod` | a soft 0..1 bump at the start of each word, times `talk` |
| `breath` | `sin` with a 2.6 s period |
| `sway` | a slower `sin` (0.8 rad/s) |
| `blink` | 0..1, closing the eyes every 2–4 s and right after each cut |
| `squash` | a 0..1 bump for 0.25 s after each pose change |

The drawing decides what they do, for example `offset: [0, 5 * breath - 6 * talk]` on the
body or `angle: "-(armR + 3 * talk * sin(time * 2.2))"` for a talking gesture. Keep every
motion low in frequency: there is no per-frame noise anywhere.

### Poses, expressions and mouth shapes

A pose or an expression maps channels to values (numbers or formulas over the signals,
such as a bouncing `hop: abs(sin(time * 4.5)) * 18`) and parts with variants to a variant
name. Channels a pose leaves out go back to their rest values. A pose change blends in
0.28 s with a small overshoot; an expression change eases in 0.25 s. Variants switch
halfway through.

`visemes: {part: mouth}` names the part whose variants are the mouth shapes: `X` rest
(required), `A` closed (m b p), `B` teeth, `C` open (e), `D` wide (a), `E` round (o),
`F` pucker (u), `G` lip on teeth (f v). A missing shape falls back to a close one.

Channels the timeline also sets when present: `look.x` and `look.y` (beat `look`) and
`turn` (beat `turn`).

## The timeline (the step's parameters)

Times (`at`, `until`) are seconds or `{"word": n, "offset": s}`: the start of word `n`
(counted from 0) of the word timings, plus an offset.

```json
[{"at": 0,
  "background": [{"drawing": "bg/sky.yaml", "depth": 0.35}, {"image": "bg/sea.jpg", "depth": 0.65},
                 {"drawing": "bg/sand.yaml", "depth": 1}],
  "actors": [{"name": "host", "x": 430, "y": 1720, "scale": 0.95, "pose": "present", "expression": "happy"}],
  "shots": [{"at": 0, "x": 480, "y": 1250, "zoom": 1.5, "push": 0.05},
            {"at": {"word": 4}, "x": 440, "y": 1010, "zoom": 2.3}],
  "beats": [{"at": {"word": 9, "offset": -0.1}, "pose": "point", "look": [0.6, 0]}],
  "props": [{"at": {"word": 12}, "until": 9, "shapes": [{"text": "360", "at": [0, 0], "size": 74}], "x": 380, "y": 535, "depth": 0.35}],
  "texts": [{"at": 2, "until": 4, "lines": ["A title"], "position": "top"}]},
 {"at": 5.75, "background": "#FAD696", "actors": [...]}]
```

- **Scenes** follow each other; the first starts at 0, every other needs `at`.
- **Background** layers are drawn in order: `color`, `image` (scaled to cover the frame),
  `drawing` (a file) or `shapes` (inline). `depth` 0..1 is parallax: 1 moves with the
  camera like the actors, 0 stays still, values between move and zoom less. Layer drawings
  can animate with `time`; `set` gives their channels values.
- **Actors** stand at `x`, `y` (the drawing's origin, in frame units at zoom 1) with
  `scale`, `flip` and `depth` (default 1), and start in `pose` and `expression` (also
  `look`, `turn`, `set`, `speaks`). Actors and props are drawn after the background layers
  whose depth is not above theirs.
- **Shots** are camera positions: centre `x`, `y` and `zoom`. Each shot cuts (with a short
  punch-in, `punch`, default 0.06) and then pushes in slowly (`push`, default 0.04 over the
  shot); `ease: s` glides from the previous shot instead of cutting.
- **Beats** change an actor (`actor` may be left out when the scene has one): `pose`,
  `expression`, `look: [x, y]`, `turn`, `set: {channel: value}` and `speaks` (whether the
  actor lip-syncs). A pose change clears earlier `look`, `turn` and `set`.
- **Props** show a `drawing`, an `image` (centred) or inline `shapes` from `at` to `until`,
  at `x`, `y` (moving to `to` over that time), with `scale`, `spin` (degrees per second),
  `depth`, `opacity`, and a pop-in (`pop`, default true).
- **Texts** are overlays drawn by the encoder, like `media.video`'s: `lines`, `position`,
  `style`, `size`, `reveal`, `highlightLast`, from `at` to `until` (default: the scene).

`sounds: [{"at", "file", "volume"}]` plays short files of the volume; `music` loops under
the voice.

## Speech

`media.align` writes `{"words": [...], "duration"}` under `timing`; `media.animate` reads
that object or the bare list from its `words` parameter (default `{{ $json.timing }}`).
Mouth shapes and loudness come straight from `internal/media/align`.

# Booking page style

The public booking page (`/book/<link>`) and the page of times offered in a mail (`/t/<link>/<n>`)
can carry your organisation's look: its colours, fonts and logo. The app itself keeps the Fluyo
look. [Architecture](architecture.md#booking-page-style) explains how it works inside.

## Who sets what

- **An admin** sets one style sheet for the organisation on the Admin page (Booking page look), with
  `fluyo admin booking set-style --file brand.css`, or with the `set_org_booking_style` tool. The
  admin also decides whether people may add their own sheet, and which outside domains pictures and
  fonts may come from (none by default).
- **A person** adds their own sheet on top under Settings › Booking link (Your page's look), with
  `fluyo booking set-style --file mine.css`, or with `set_booking_page_style`, while the admin allows
  it. When the admin takes that back, the sheet is kept but no longer served.

Both editors show a preview of the booking page with the sheet as typed, before it is saved.

## Rules a sheet keeps to

Saving refuses a sheet that breaks one, and says which:

- At most 64 KB.
- No `@import`: put the rules in the sheet itself.
- `url()` only to a `data:image/…` or `data:font/…` URL, to `#id`, or to an `https://` address on an
  allowed domain or one of its subdomains, without a port. `image-set()`, `image()` and `src()` are refused;
  name each picture or font with `url()`.
- No name `fluyo-pin`: that is the cascade layer of Fluyo's pin sheet (below), so `@layer fluyo-pin`
  and `@layer fluyo-pin.x` are refused, with escapes decoded.

Fluyo reads the sheet the way a browser does (CSS Syntax 3): newlines normalised, comments
skipped, escapes decoded and a quoted `url()` read as a string, so none of these hides a URL or a name.

The pages also carry a Content-Security-Policy that loads styles only from Fluyo, pictures and fonts
only from Fluyo, `data:` URLs and the allowed domains, and nothing inline. A load that slips past the
check is blocked by the browser.

## What a sheet cannot change

After your sheets, the page loads a small Fluyo sheet that pins these properties of the booking
controls (lengths, month, days, times, the form and its buttons), of the privacy line under the page,
and of every element around them: `display`, `visibility`, `opacity`, `position`, `clip-path`,
`content-visibility`, `pointer-events`, `interactivity`, `transform`, `translate`, `scale`, `rotate`,
`overflow`, `max-height`, `filter`, `mask` and `zoom`. It wins over any rule of yours, `!important`
and cascade layers included, a layer named inside `fluyo-pin` too.

What the pin does not cover, so a careless or hostile sheet can still make a control or the privacy
line hard to see or reach:

- colour and type: `color: transparent`, a colour equal to the background, `font-size: 0`,
  `line-height`, `text-indent`, `letter-spacing`;
- size: `width`, `height`, `max-width`, `min-*` and `padding` or `margin` that shrink or push an
  element away;
- covering: an element or a `::before` / `::after` placed over a control with `position` and
  `z-index` (elements outside the list above, and pseudo-elements, are not pinned);
- `content` on a pseudo-element, which adds text but cannot remove the page's own;
- `transition`: a transition outranks `!important`, so a very long `transition` on `opacity` keeps
  Book and Next: your details at their dimmed look after they become usable. They still take a
  click.

Colours, fonts, sizes, borders, spacing and backgrounds are yours to change; the admin decides who
may write a sheet at all.

## Order and specificity

The page loads its own styles, then the organisation's sheet, then the person's, then the pin sheet.
A rule of yours wins over the page's own when it is at least as specific. The page's own rules are
scoped by Svelte (a class plus a generated class), so start a rule with `.fluyo-page` to match them:
`.fluyo-page .fluyo-slot { border-radius: 0; }`. The simplest way to recolour the page is to set the
design tokens on `.fluyo-page`; every part of the page uses them:

```css
.fluyo-page {
  --accent: #0b6e4f;        /* buttons, the picked day and time */
  --accent-hover: #095c42;
  --on-accent: #ffffff;     /* text on the accent */
  --accent-tint: #e3f1ec;   /* days with free times */
  --accent-ink: #0b6e4f;
  --ground: #fbfaf7;        /* the page behind the card */
  --surface: #ffffff;       /* the card and the time buttons */
  --ink: #1d1d1b;           /* text */
}
```

A font goes on `.fluyo-page` itself and in the two font tokens the headings and small text use:

```css
.fluyo-page {
  font-family: "Okafor Sans", system-ui, sans-serif;
  --font-sans: "Okafor Sans", system-ui, sans-serif;
  --font-display: "Okafor Sans", system-ui, sans-serif;
}
```

## Class names

These names are stable: they stay as they are across Fluyo releases.

| Class | What it is |
| --- | --- |
| `.fluyo-page` | The whole page; `.fluyo-page-book` on a booking page, `.fluyo-page-offer` on offered times |
| `.fluyo-frame` | The centred column holding everything |
| `.fluyo-logo` | An empty place for your logo, above the person's picture; hidden until a sheet gives it `display: block`, a size and a `background` |
| `.fluyo-intro` | The left part: the person, the title, the length and the time zone |
| `.fluyo-host` | The person's name |
| `.fluyo-title` | The page's title, such as "Intro call with Noor" |
| `.fluyo-line` | A line with an icon: the length, the time zone, the mail the times came from |
| `.fluyo-lengths`, `.fluyo-length` | The length choice and each of its buttons |
| `.fluyo-card` | The card with the calendar and times (also the card of a page that is not available) |
| `.fluyo-message` | The card that says the page is not available or did not load |
| `.fluyo-layout` | The row of the intro and the card on a booking page |
| `.fluyo-month`, `.fluyo-month-head`, `.fluyo-month-nav` | The month, its heading row and the previous and next buttons |
| `.fluyo-days`, `.fluyo-day` | The grid of days and each day with free times |
| `.fluyo-times` | The column with the times of the picked day |
| `.fluyo-label` | Morning, Afternoon, or a day's name above its times |
| `.fluyo-slots`, `.fluyo-slot` | A group of times and each time's button |
| `.fluyo-next` | Next: your details |
| `.fluyo-taken` | The notice that a time was booked by someone else meanwhile |
| `.fluyo-details`, `.fluyo-back` | The form with the visitor's name and address, and Pick another time |
| `.fluyo-fields`, `.fluyo-field`, `.fluyo-input` | The fields, each label with its field, and each field |
| `.fluyo-actions`, `.fluyo-submit` | The row with the Book button, and the button |
| `.fluyo-done` | What the page says once a time is booked |
| `.fluyo-offer-times`, `.fluyo-offer-day`, `.fluyo-offer-form` | On offered times: the times, one day of them, and the name and address |
| `.fluyo-privacy` | The line under the page: what the page shows and where the visitor's details go |

## Example

A colour, a font from an allowed domain and a logo as a data: URL:

```css
@font-face {
  font-family: "Okafor Sans";
  src: url(https://fonts.gstatic.com/s/okaforsans/v1/regular.woff2) format("woff2");
}
.fluyo-page {
  --accent: #b3261e;
  --on-accent: #ffffff;
  font-family: "Okafor Sans", system-ui, sans-serif;
  --font-sans: "Okafor Sans", system-ui, sans-serif;
  --font-display: "Okafor Sans", system-ui, sans-serif;
}
.fluyo-title { color: #b3261e; }
.fluyo-logo {
  display: block;
  width: 160px;
  height: 48px;
  background: url(data:image/png;base64,iVBORw0KGgo…) left / contain no-repeat;
}
```

The font needs `fonts.gstatic.com` among the admin's allowed domains.

## Allowed domains also receive

A domain the admin allows is where the page fetches pictures and fonts from, and so also somewhere a
sheet can send to: every fetch tells its host when a visitor opened the page, and a font split by
`unicode-range` on `.fluyo-input` tells the font host which characters a visitor typed into the form.
Allow only hosts your organisation trusts with that, such as your own CDN or a font service you
use. Never allow a domain where anyone can put files and read the access log, such as `github.io` or
the shared subdomains of a public CDN. With no domains allowed, a sheet can load only `data:` URLs and
sends nothing anywhere.

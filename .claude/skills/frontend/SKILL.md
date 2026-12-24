---
name: frontend
description: How to design and build the user interface of this project. Use before any change to www/ (HTML, CSS, JavaScript), and for new pages, forms, dialogs, tables, dashboards, button names, error messages, colours, layout, phone or dark-mode work, and when reviewing how something looks.
---

# Frontend

Plain HTML, CSS and ES modules in `www/`, with no build step. Reuse what is there before adding anything.

## Before you start

- **Large change or new flow:** make a clickable prototype and get a yes before you build it. List the functions that must survive a redesign.
- **Use realistic data:** none, a few and very many rows, long names, long emails.
- **Pick one word per thing.** The same action has the same name on every page. Use words the reader would use.
- **Unclear visual request:** ask for a screenshot instead of guessing which element is meant.

## Rules

### What the eye sees first
- Each page answers in three seconds: where am I, what do I do now, what happens next.
- At most one filled button (`.button`) per section or dialog. Others are `.button quiet`.
- Labels and values are clear, and missing values ("None yet") are muted, never the other way round.
- Overview first, details after one press. Fold long secondary lists and show their count.
- Show a change where it happens, not in a separate panel.

### Visual hierarchy: what is where, before reading
- **Layers:** `--sunken` (side menu, table heads) behind `--ground` (page) behind `--surface` (panels, fields).
  Put content in a `.panel`. Do not leave it white on white.
- **One colour per kind of thing**, the same on every page:

  | Colour | Means |
  |---|---|
  | `--people` blue | Users |
  | `--places` green | Locations |
  | `--access` purple | Admin roles, and who gets in |
  | `--wait` amber | Waiting, or needs attention |
  | `--bad` red | Failed, blocked or deletes |
  | grey | Everything else |

- **One icon per kind of thing or action**, always next to a word. Mark the menu item, page title and search result
  of a section with the same icon.
- A badge is for something people look for down a list, such as a role, a location or a problem. Plain facts such as
  dates stay plain text. If everything is coloured, nothing stands out.

### Text and size
- No text under 16 px (`1rem`), fields included: iPhones zoom in on smaller ones. If it does not fit, write less.
- Everything you can press is at least 44 px (`2.75rem`) high. An icon fills its button.
- Text columns stay under about 60 characters.

### Colour and contrast
- Use the variables at the top of `style.css`. Never write a colour anywhere else.
- Contrast is at least 4.5:1 for text and 3:1 for the edges of fields and buttons. Measure it in light and dark.
- `--line` is only for decorative dividers. It is too faint for the edge of something you can press.
- A colour never stands alone: a word or an icon with a word says the same thing.

### Buttons and navigation
- A button says what happens: "Create link", not "OK". It must do just that, not only open a page.
- What can be pressed looks like it, and what looks like it can be pressed on its whole surface.
- Keep buttons with opposite effects apart or clearly different.
- There is always a way back, and every dialog can be closed on a phone.

### Forms
- The label is above the field. A placeholder is only an example, never the label.
- Say what is optional, and explain a field whose purpose is not obvious with a `.hint`.
- Do not ask twice for the same thing, and never empty or redraw a field while someone types.
- Allow several choices if reality has several.
- Ask before throwing away a lot of typing, or before something that cannot be undone (`ask()`).

### Feedback
- Each press gives a visible answer at once. Longer work shows progress and can be retried.
- Say "saved" only when everything is saved. Lists and numbers update without reloading.
- Errors stay until the person has acted. Say which field and what to do, never only "invalid".
- Build all four states: loading, empty (with the next step), failed and done.
- A number above a list counts that same list.
- Do not promise what the app does not do, such as an email it does not send.

### Layout
- Nothing jumps or flashes while a page loads. Call `start()` first in the page's script, copy the `<head>` of an existing
  page (it holds back the first paint until the menu is there), and never clear something before its replacement is ready.
- Phones and computers each get a layout that suits them. No sideways scrolling, and tables become cards.
- Nothing overlaps with long content. Give text equal space above and below in boxes.

## What this project already has

| Need | Use |
|---|---|
| Colours, sizes, components | `www/assets/style.css` |
| Name, main menu, settings menu | `MENU` and `SETTINGS` in `www/assets/app.js` |
| Load the user and draw the menus | `await start()`, or `start({ roles: [...] })` |
| API calls | `api(path, method, body)`, which throws an error with a readable message |
| Build elements | `el(tag, props, ...children)`. Never `innerHTML` |
| Icons | `icon('users')`, or `icon('users', 'tile')` for the coloured square. The shapes are in `www/assets/icons.svg` (Phosphor: duotone for things, bold for actions) |
| Badges | `roleBadge(role)`, `placeBadge(name)`, `noPlace()` |
| Search in Settings | `ENTRIES` in `www/assets/search.js`. Add each new setting, with other words people may search for |
| Link straight to a field | `data-jump` on the form or button, and `jump()` last in the page's script |
| Forms | `onSubmit(form, send)`: blocks double clicks and shows errors in `.message` |
| Done, and failed | `notice(text)` goes away by itself, `problem(text)` stays |
| Confirm | `await ask(title, text, action)` |
| Password fields | `passwordFields()` adds Show, and the rules with `data-rules` |
| Close a dialog | a button with `data-close` |

**New settings page:** copy `www/signup.html`, then add it to `SETTINGS` and to the search (`ENTRIES`).

**Look:** warm grey layers with white panels, near-black ink, one strong brand colour as a full band, large heavy headings, straight
edges with small corners. Avoid what makes a page look generated: gradients, glass, rows of identical icon
cards, emoji as icons, decorative badges and filler text.

**Security:** the server sends a strict content policy that also blocks `innerHTML` and similar in the browser. No inline scripts or `style` attributes in HTML, and nothing
from other sites. Hiding something in the menu is not protection, so the API must check the role too.

**Private data:** what is searched for or typed never goes in logs, traces or metrics. A new important action gets a line in
the activity log: `record()` in `api-service/internal/repository/activity_repo.go`, and a sentence in `www/assets/activity.js`.

**Speed:**

- Requests that do not depend on each other start together: use `ahead(path)` before `await start()`.
- Lists come in pages from the API. Never load everything and filter in the browser.
- Wait until typing pauses (about 200 ms) before searching, and ignore answers to older searches.
- Load data for menus and search only when it is first needed, and reuse it.
- No libraries, fonts or images without a clear need. New icons go in `icons.svg`, not in files of their own.
- A new query must stay fast with many rows. Try it with 100,000, and look for work done once per row.

## Before you say it is done

1. Open the page in a real browser and look at it: 360–390 px, tablet (about 820 and 1024 px) and computer, light and dark.
2. Try each role, no rows, many rows and long names.
3. Use it with the keyboard only: visible focus, sensible order, Escape closes dialogs.
4. Make a request fail, and read the message as someone who does not know the system.
5. Check that the browser console has no errors and that nothing scrolls sideways.
6. Tell the user what you could not try, such as a real phone.

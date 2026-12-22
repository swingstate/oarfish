# Visual refresh (VR1)

Status: design record of step VR0. VR1a and VR1b are built; the device check of VR1b is open. [`UI.md`](UI.md#visual-refresh-vr1) describes what is built and names what VR1b left out; where the two differ, `UI.md` and the specification apply. Decisions: [D-C122 and D-C125](DECISIONS.md).

The design follows an owner's mockup that is not stored in this repository. These pages describe it in words. A VR1 task reads it from the owner's folder when it needs a picture. The stage labels in the mockup are its author's proposal; the classes below are the ones that count.

| File | Content |
|---|---|
| [`inventory.md`](ui-refresh/inventory.md) | What the repository shows today, page by page |
| [`elements.md`](ui-refresh/elements.md) | Every mockup element with its class, and the mockup defects that are not carried over |
| [`design.md`](ui-refresh/design.md) | Tokens, shell and header, theme choice, components, pages, plugin frames |
| [`api-fields.md`](ui-refresh/api-fields.md) | The routes and fields VR1 reads, and what is wanted but not in VR1 |
| [`build-plan.md`](ui-refresh/build-plan.md) | VR1a and VR1b: work, files, tests, budgets, device check, release |

## Rules of VR1 (D-C125)

1. VR1 adds no function and no write path. What the device cannot do today stays out, however the mockup shows it (specification 7.1).
2. The mockup is not stored in the repository.
3. Theme choice "Hell", "Dunkel", "Automatisch", default "Automatisch", in Einstellungen under "Darstellung". Kept in the browser only, applied before the first paint, never sent to the server.
4. A header strip may only hold what exists today: page title, connection indicator, user menu, update notice.
5. Web-Terminal is classified "later step, no VR1 element". It needs its own decision against the baseline "no shell executor" before any design.
6. German and English stay, from the existing resources (ORB-GEN-006). Mockup texts are proposals. The text rules of `UI.md` apply.
7. Plugin parts follow [`PLUGIN_CONTRACT.md`](PLUGIN_CONTRACT.md) and `UI.md`, section "Plugins". Where the mockup breaks this, the mockup loses.

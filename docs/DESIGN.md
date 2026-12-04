# Design

How Mayoi should feel. What a test can check, a test checks, and is named here only by its test; what is left is
for review. The website has its own, in `website/DESIGN.md`.

The order: it works, then it is easy, then it looks good. Polish never covers a broken interaction.

## Motion

- Lengths come from the tokens of `cmd/mayoi/motion.go` (`TestMotionUsesTokens`).
- What a person does a hundred times a day does not move: a dialog opened by a key shows at once (`keyedOpen`), by
  the pointer it fades in over `motionShow`.
- Motion says where something came from, or that a state changed. Looking nice is not a reason.
- Coming in and going out ease out; moving across the screen eases in and out. Nothing eases in.
- Going out is shorter and smaller than coming in.
- With Reduce Motion on, nothing moves: colors fade at most.
- Something visible changes within a frame of the key or click, even when the work takes longer.
- What refreshes on its own does so quietly; work a person asked for says so after `readingShows`.

## Stability

- A state that changes moves nothing else, and hover never moves what is clicked. Mark the chosen by color, not
  weight; numbers that change in place use tabular digits (`FontFeatures("tnum")`).
- In Live Preview only the caret's lines change, and what loads keeps its place. The tests that hold this are named
  `TestLive…`; add one beside them for a new block or gesture.
- In the settings, a row that changes keeps its height and its control's place (`TestPrefsResetHoldsStill`), and
  Escape goes back to the sidebar (`TestPrefsEscapeToSidebar`).

## States

- Each surface shows each of its states: empty, loading, error, offline or reconnecting, and with no permission.
- Add a state to `galleryStates` when you add a surface; `GALLERY=<dir> go test -run TestGallery ./cmd/mayoi` renders
  them all into `<dir>/index.html`; `galleryPrefs` shows the settings window's.

## Speed

`TestBudgets` (`cmd/mayoi/budget_test.go`) holds the cost of a frame. A change that needs more raises a budget in
the same commit and says why.

## Failure

- A failure says what happened, keeps what the person needs to understand it, and offers the next step
  (`TestCopyRules` holds a timeout to it).
- Nothing that failed vanishes.
- Where a failure has no next step of its own, offer **Help → Report a Problem…** (`reportURL`).

## Words

`TestCopyRules` checks the catalogs in `locales/`. For review:

- Let the layout explain the screen. Drop a subtitle or helper text that restates a label. Keep labels of fields and
  the accessible names of icon buttons.
- One verb for one action across the app.
- Confirm only what cannot be undone.
- A time within a week reads as how long ago ("3 days ago"); older, as a date ("Mar 4", "Mar 4, 2024").

## Look

- The page is flat: shadows only for what floats (`floating`), no box in a box.
- An inner radius is the outer one less the padding between them.
- The accent is for the one thing that matters on a screen. In the settings, that is what changed and the section
  that has the keyboard (`TestPrefsFolderMarksItsOwn`).

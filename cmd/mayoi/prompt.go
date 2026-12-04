package main

import (
	"cmp"
	"mayoi/locales"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// prompt asks for a name, as for a new file: done gets it, and returns
// why it cannot be taken, "" to close the prompt.
type prompt struct {
	title, hint string
	value       string
	err         string
	done        func(value string) string
	selected    bool
	// optional lets the value be empty.
	optional bool
	// valueLabel and descriptionLabel name the two fields of a prompt
	// that asks for more than a name, as a tag's name and description,
	// which it shows above them; descriptionLabel is "" for one field.
	valueLabel, descriptionLabel string
	description                  string
	// check labels a box under the fields, as whether to push what is
	// made, none for ""; options name the ways its action can go, the one
	// chosen as option, shown beside the box by name when there is one
	// and as a menu named optionLabel when there are several. checked is
	// whether the box is ticked, which done reads.
	check       string
	checked     bool
	options     []string
	option      string
	optionLabel string
	// cancel runs as the prompt closes without a value, when set.
	cancel func()
}

// cancelPrompt closes the prompt without a value.
func (a *app) cancelPrompt() {
	if pr := a.prompt; pr != nil {
		a.prompt = nil
		if pr.cancel != nil {
			pr.cancel()
		}
	}
}

func (a *app) promptView(c *ui.Context) {
	pr := a.prompt
	if pr == nil {
		return
	}
	p := a.pal
	submit := func() {
		if msg := pr.done(pr.value); msg != "" {
			pr.err = msg
			return
		}
		a.prompt = nil
	}
	ui.Overlay(c, func() {
		back := a.dialogBack(c)
		back.Children(func() {
			box := a.floating(c, ui.Column(c).Width(420).MaxWidthPercent(92).Margin(titleBarH+8, 0, 0, 0).Padding(14, 16).Gap(10).Radius(10), true).
				Role(ui.RoleDialog).Label(pr.title)
			box.Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					// The title keeps its line: a long path's hint gives way.
					ui.Text(c, pr.title).FontSize(13).FontWeight(600).TextColor(p.text).SingleLine().Shrink(0)
					ui.Text(c, pr.hint).FontSize(12).TextColor(p.faint).SingleLine().Shrink(1)
				})
				// A field with a label gets it above, as a tag's name and
				// description; one without keeps the title above it.
				field := func(label string, input func()) {
					if label == "" {
						input()
						return
					}
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, label).FontSize(12).TextColor(p.muted)
						input()
					})
				}
				field(pr.valueLabel, func() {
					in := a.textKeys(ui.TextInput(c.Key("prompt-"+pr.title), &pr.value)).AutoFocus().FontSize(13).
						Label(cmp.Or(pr.valueLabel, pr.title))
					if !pr.selected {
						// Select the name without its extension, as Finder does.
						pr.selected = true
						in.SetTextSelection(0, stemLen(pr.value))
					}
					if pr.err != "" {
						in.Error(pr.err)
						ui.Text(c, pr.err).FontSize(12).TextColor(p.dangerFg)
					}
					if in.Changed() {
						pr.err = ""
					}
					if in.Submitted() {
						submit()
					}
				})
				if pr.descriptionLabel != "" {
					field(pr.descriptionLabel, func() {
						desc := a.textKeys(ui.TextInput(c.Key("prompt-description"), &pr.description)).FontSize(13).Label(pr.descriptionLabel)
						if desc.Submitted() {
							submit()
						}
					})
				}
				if pr.check != "" {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Checkbox(c.Key("prompt-check"), &pr.checked, pr.check)
						switch len(pr.options) {
						case 0:
						case 1:
							ui.Text(c, pr.option).FontSize(12.5).TextColor(p.text).SingleLine()
						default:
							ui.Select(c.Key("prompt-option"), &pr.option, pr.options).Label(pr.optionLabel)
						}
					})
				}
				ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
					if ui.Button(c, locales.ButtonCancel()).Clicked() {
						a.cancelPrompt()
					}
					if ui.PrimaryButton(c, strings.TrimSuffix(pr.title, "…")).Disabled(!pr.optional && strings.TrimSpace(pr.value) == "").Clicked() {
						submit()
					}
				})
			})
			if box.PressedOutside() || back.OverlayShortcut(0, ui.KeyEscape) {
				a.cancelPrompt()
			}
		})
	})
}

// confirm asks whether to go on with something, as discarding changes:
// run runs once the button named ok is chosen, runAlternate once the
// one named alternate is. okShort and alternateShort name them when the
// window is too narrow for three buttons.
type confirm struct {
	title, message, ok string
	danger             bool
	run                func()
	alternate          string
	runAlternate       func()
	// cancel runs as the dialog is put off, by Cancel, Escape or a click
	// outside it.
	cancel         func()
	okShort        string
	alternateShort string
	// choices are the ways to go on that the dialog offers, choice the
	// one chosen, whose message it shows: a danger one makes the button
	// red.
	choices []confirmChoice
	choice  int
	// check labels a checkbox under the message, as "Don't ask again",
	// none for "", and checked is whether it is ticked, which run reads.
	check   string
	checked bool
}

// confirmChoice is a way to go on that a confirm offers.
type confirmChoice struct {
	label, message string
	danger         bool
}

// present shows a question the person asked for, as with a command: one
// shown already waits its turn again, first.
func (a *app) present(cf *confirm) {
	if a.confirm != nil {
		a.asks = slices.Insert(a.asks, 0, a.confirm)
	}
	a.confirm = cf
	a.invalidate()
}

// ask asks a question in the background, as a save's conflict: it waits
// for the box shown, if any, to close.
func (a *app) ask(cf *confirm) {
	a.asks = append(a.asks, cf)
	a.nextAsk()
}

// dismiss closes the question shown without going on, telling whoever
// asked.
func (a *app) dismiss() {
	cf := a.confirm
	a.confirm = nil
	if cf != nil && cf.cancel != nil {
		cf.cancel()
	}
	a.nextAsk()
}

// nextAsk shows the question waiting first once no box is shown.
func (a *app) nextAsk() {
	if len(a.asks) == 0 || a.overlaid() {
		return
	}
	a.confirm, a.asks = a.asks[0], a.asks[1:]
	a.invalidate()
}

// overlaid tells whether a box is shown over the window: a question, a
// prompt or a picker.
func (a *app) overlaid() bool {
	return a.confirm != nil || a.prompt != nil || a.signin != nil || a.diagram != nil ||
		a.quick.open || a.branches.open || a.stashes.open || a.prs.open || a.checks.open ||
		a.worktrees.open || a.repositories.picker.open || a.recents.open || a.pluginPick.open ||
		a.themes.open || a.remotePick.open || a.conflicts.open
}

func (a *app) confirmView(c *ui.Context) {
	// A box closed since, as a picker, makes way for the question waiting.
	a.nextAsk()
	cf := a.confirm
	if cf == nil {
		return
	}
	p := a.pal
	width := float32(420)
	viewport, _ := c.Size()
	okLabel, alternate := cf.ok, cf.alternate
	compact := cf.alternate != "" && viewport < 560
	if compact {
		okLabel, alternate = cmp.Or(cf.okShort, okLabel), cmp.Or(cf.alternateShort, alternate)
	}
	if cf.alternate != "" {
		width = 560
	}
	ui.Overlay(c, func() {
		back := a.dialogBack(c)
		back.Children(func() {
			box := a.floating(c, ui.Column(c).Width(width).MaxWidthPercent(92).Margin(titleBarH+8, 0, 0, 0).Padding(14, 16).Gap(10).Radius(10), true).
				Role(ui.RoleDialog).Label(cf.title)
			box.Children(func() {
				ui.Text(c, cf.title).FontSize(13).FontWeight(600).TextColor(p.text)
				if cf.message != "" {
					// Clipped, so that a path too long to break cannot widen the box.
					ui.Text(c, cf.message).FontSize(12.5).TextColor(p.muted).ClipX()
				}
				if len(cf.choices) > 0 {
					labels := make([]string, len(cf.choices))
					for i, ch := range cf.choices {
						labels[i] = ch.label
					}
					ui.Segmented(c.Key("confirm-choice"), &cf.choice, labels...)
					ch := cf.choices[min(max(cf.choice, 0), len(cf.choices)-1)]
					col := p.muted
					if ch.danger {
						col = p.dangerFg
					}
					ui.Text(c, ch.message).FontSize(12.5).TextColor(col).ClipX()
				}
				if cf.check != "" {
					// Return chooses the button named ok with the checkbox
					// focused too, as Space ticks it.
					ui.Checkbox(c.Key("confirm-check"), &cf.checked, cf.check).OnShortcut(0, ui.KeyEnter, func() {
						if a.confirm == cf {
							a.confirm = nil
							cf.run()
						}
					})
				}
				buttons := ui.Row(c).Gap(8).Justify(ui.End)
				buttons.Children(func() {
					cancel := ui.Button(c, locales.ButtonCancel())
					if compact {
						cancel.FontSize(12).Padding(6, 8)
					}
					if cancel.Clicked() {
						a.dismiss()
					}
					if alternate != "" {
						button := ui.Button(c, alternate)
						if compact {
							button.FontSize(12).Padding(6, 8)
						}
						if button.Clicked() {
							a.confirm = nil
							cf.runAlternate()
						}
					}
					ok := ui.PrimaryButton(c, okLabel).AutoFocus()
					if compact {
						ok.FontSize(12).Padding(6, 8)
					}
					if cf.danger || len(cf.choices) > 0 && cf.choices[min(max(cf.choice, 0), len(cf.choices)-1)].danger {
						bg := p.dangerFill
						switch {
						case ok.Pressed():
							bg = p.dangerPressed
						case ok.Hovered():
							bg = p.dangerHover
						}
						ok.Background(bg).TextColor(p.dangerText)
					}
					if ok.Clicked() {
						a.confirm = nil
						cf.run()
					}
				})
			})
			if box.PressedOutside() || back.OverlayShortcut(0, ui.KeyEscape) {
				a.dismiss()
			}
		})
	})
}

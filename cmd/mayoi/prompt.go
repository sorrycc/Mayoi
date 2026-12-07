package main

import (
	"cmp"
	"mayoi/locales"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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

func (a *app) promptView() {
	liveOn(func() *prompt { return a.prompt }, func(pr *prompt) {
		if pr != nil {
			a.promptBox(pr)
		}
	})
}

// promptBox is the box of the prompt pr, made as it shows.
func (a *app) promptBox(pr *prompt) {
	pc := func(get func(p *palette) s.Color) func() s.Color { return follow(func() s.Color { return get(a.pal) }) }
	submit := func() {
		if msg := pr.done(pr.value); msg != "" {
			pr.err = msg
			a.invalidate()
			return
		}
		if a.prompt == pr {
			a.prompt = nil
		}
		a.invalidate()
	}
	ui.Overlay(func() {
		back := a.dialogBack()
		back.Children(func() {
			box := a.floating(ui.Column().Style(s.Width(420), s.MaxWidth(s.Percent(92)), s.Margin(titleBarH+8, 0, 0, 0), s.Padding(14, 16), s.Gap(10), s.Radius(10)), true).
				Role(ui.RoleDialog).Label(pr.title)
			box.Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					// The title keeps its line: a long path's hint gives way.
					ui.Text(pr.title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(pc(func(p *palette) s.Color { return p.text })), s.SingleLine(true), s.NoShrink(true))
					ui.Text(pr.hint).Style(s.FontSize(12), s.TextColor(pc(func(p *palette) s.Color { return p.faint })), s.SingleLine(true), s.Shrink(1))
				})
				// A field with a label gets it above, as a tag's name and
				// description; one without keeps the title above it.
				field := func(label string, input func()) {
					if label == "" {
						input()
						return
					}
					ui.Column().Style(s.Gap(4)).Children(func() {
						ui.Text(label).Style(s.FontSize(12), s.TextColor(pc(func(p *palette) s.Color { return p.muted })))
						input()
					})
				}
				field(pr.valueLabel, func() {
					in := ui.TextInput(bound(&pr.value))
					// Select the name without its extension, as Finder does.
					in.SetTextSelection(0, stemLen(pr.value))
					pr.selected = true
					a.textKeys(in.Element).Key("prompt-" + pr.title).AutoFocus().Style(s.FontSize(13)).
						Label(cmp.Or(pr.valueLabel, pr.title)).Error(func() string { tick(); return pr.err })
					ui.Show(follow(func() bool { return pr.err != "" }), func() {
						ui.Text(func() string { tick(); return pr.err }).Style(s.FontSize(12), s.TextColor(pc(func(p *palette) s.Color { return p.dangerFg })))
					})
					in.OnChange(func() { pr.err = "" })
					in.OnSubmit(submit)
				})
				if pr.descriptionLabel != "" {
					field(pr.descriptionLabel, func() {
						desc := ui.TextInput(bound(&pr.description))
						a.textKeys(desc.Element).Key("prompt-description").Style(s.FontSize(13)).Label(pr.descriptionLabel)
						desc.OnSubmit(submit)
					})
				}
				if pr.check != "" {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Checkbox(bound(&pr.checked), pr.check).Key("prompt-check")
						switch len(pr.options) {
						case 0:
						case 1:
							ui.Text(pr.option).Style(s.FontSize(12.5), s.TextColor(pc(func(p *palette) s.Color { return p.text })), s.SingleLine(true))
						default:
							ui.Select(bound(&pr.option), pr.options).Key("prompt-option").Label(pr.optionLabel)
						}
					})
				}
				ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button(locales.ButtonCancel()).OnClick(func() {
						a.cancelPrompt()
						a.invalidate()
					})
					ui.PrimaryButton(strings.TrimSuffix(pr.title, "…")).Disabled(follow(func() bool { return !pr.optional && strings.TrimSpace(pr.value) == "" })).OnClick(submit)
				})
			})
			box.OnPressOutside(func() {
				a.cancelPrompt()
				a.invalidate()
			})
			back.OverlayShortcut(0, ui.KeyEscape, func() {
				a.cancelPrompt()
				a.invalidate()
			})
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

func (a *app) confirmView() {
	// A box closed since, as a picker, makes way for the question waiting.
	live(a.nextAsk)
	liveOn(func() *confirm { return a.confirm }, func(cf *confirm) {
		if cf != nil {
			a.confirmBox(cf)
		}
	})
}

// confirmBox is the box of the question cf, made as it shows.
func (a *app) confirmBox(cf *confirm) {
	c := ui.Current()
	pc := func(get func(p *palette) s.Color) func() s.Color { return follow(func() s.Color { return get(a.pal) }) }
	compact := func() bool { return cf.alternate != "" && c.Size().Get().Width < 560 }
	small := frameStyle(func() s.Attr {
		if compact() {
			return s.Of(s.FontSize(12), s.Padding(6, 8))
		}
		return s.Attr{}
	})
	width := float32(420)
	if cf.alternate != "" {
		width = 560
	}
	run := func() {
		if a.confirm == cf {
			a.confirm = nil
			cf.run()
		}
		a.invalidate()
	}
	ui.Overlay(func() {
		back := a.dialogBack()
		back.Children(func() {
			box := a.floating(ui.Column().Style(s.Width(width), s.MaxWidth(s.Percent(92)), s.Margin(titleBarH+8, 0, 0, 0), s.Padding(14, 16), s.Gap(10), s.Radius(10)), true).
				Role(ui.RoleDialog).Label(cf.title)
			box.Children(func() {
				ui.Text(cf.title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(pc(func(p *palette) s.Color { return p.text })))
				if cf.message != "" {
					// Clipped, so that a path too long to break cannot widen the box.
					ui.Text(cf.message).Style(s.FontSize(12.5), s.TextColor(pc(func(p *palette) s.Color { return p.muted })), s.Overflow(s.ClipX))
				}
				if len(cf.choices) > 0 {
					labels := make([]string, len(cf.choices))
					for i, ch := range cf.choices {
						labels[i] = ch.label
					}
					ui.Segmented(bound(&cf.choice), labels...).Key("confirm-choice")
					live(func() {
						ch := cf.choices[min(max(cf.choice, 0), len(cf.choices)-1)]
						col := a.pal.muted
						if ch.danger {
							col = a.pal.dangerFg
						}
						ui.Text(ch.message).Style(s.FontSize(12.5), s.TextColor(col), s.Overflow(s.ClipX))
					})
				}
				if cf.check != "" {
					// Return chooses the button named ok with the checkbox
					// focused too, as Space ticks it.
					ui.Checkbox(bound(&cf.checked), cf.check).Key("confirm-check").OnShortcut(0, ui.KeyEnter, run)
				}
				ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button(locales.ButtonCancel()).Style(small).OnClick(func() {
						a.dismiss()
						a.invalidate()
					})
					if cf.alternate != "" {
						ui.Button(func() string {
							if compact() {
								return cmp.Or(cf.alternateShort, cf.alternate)
							}
							return cf.alternate
						}).Style(small).OnClick(func() {
							if a.confirm == cf {
								a.confirm = nil
								cf.runAlternate()
							}
							a.invalidate()
						})
					}
					ok := ui.PrimaryButton(func() string {
						if compact() {
							return cmp.Or(cf.okShort, cf.ok)
						}
						return cf.ok
					}).AutoFocus()
					ok.Style(small, frameStyle(func() s.Attr {
						if !cf.danger && (len(cf.choices) == 0 || !cf.choices[min(max(cf.choice, 0), len(cf.choices)-1)].danger) {
							return s.Attr{}
						}
						p := a.pal
						return s.Of(s.Background(p.dangerFill), s.TextColor(p.dangerText),
							s.Hover(s.Background(p.dangerHover)), s.Pressed(s.Background(p.dangerPressed)))
					}))
					ok.OnClick(run)
				})
			})
			box.OnPressOutside(func() {
				a.dismiss()
				a.invalidate()
			})
			back.OverlayShortcut(0, ui.KeyEscape, func() {
				a.dismiss()
				a.invalidate()
			})
		})
	})
}

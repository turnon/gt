package tree

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// alertDialog is a confirmation dialog with square corners, matching the
// window's other dialogs.
func alertDialog(open *ui.Signal[bool], title, message *ui.Signal[string], buttons ...ui.AlertButton) {
	def := -1
	for i, b := range buttons {
		if !b.Destructive {
			def = i
		}
	}
	c := ui.Current()
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label(title)
		panel.Style(s.MinWidth(280), s.MaxWidth(420), s.Radius(0))
		ui.Text(title).Style(s.FontWeight(s.Bold), s.FontSize(func() float32 { return c.Theme().FontSize + 2 }))
		ui.Text(message).Style(s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End), s.Padding(8, 0, 0, 0)).Children(func() {
			for i, b := range buttons {
				var el ui.Element
				if i == def {
					el = ui.PrimaryButton(b.Label)
				} else {
					el = ui.Button(b.Label)
				}
				el.Style(s.MaxWidth(s.Fill), s.Radius(0))
				if b.Destructive {
					el.Style(s.TextColor(s.Palette.Danger))
				}
				el.OnClick(func() {
					open.Set(false)
					if b.OnClick != nil {
						b.OnClick()
					}
				})
				if i == def {
					el.Focus()
				}
			}
		})
	})
}

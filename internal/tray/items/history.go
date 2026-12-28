package items

import (
	"fyne.io/systray"
	"gabe565.com/nightscout-menu-bar/internal/assets"
	"gabe565.com/nightscout-menu-bar/internal/config"
	"gabe565.com/nightscout-menu-bar/internal/nightscout"
)

// maxHistory limits the menu's length, since the server controls how many are returned.
const maxHistory = 12

type History struct {
	*systray.MenuItem
	Subitems []*systray.MenuItem
}

func NewHistory() History {
	item := systray.AddMenuItem("History", "")
	item.SetTemplateIcon(assets.History, assets.History)
	vals := make([]*systray.MenuItem, 0, 4)
	return History{item, vals}
}

// Update shows the given readings, hiding any leftover items.
func (h *History) Update(readings []nightscout.Reading, data config.Data) {
	readings = readings[:min(len(readings), maxHistory)]
	for i, reading := range readings {
		title := reading.String(data)
		if i < len(h.Subitems) {
			h.Subitems[i].SetTitle(title)
			h.Subitems[i].Show()
			continue
		}
		entry := h.AddSubMenuItem(title, "")
		entry.Disable()
		h.Subitems = append(h.Subitems, entry)
	}
	for _, entry := range h.Subitems[len(readings):] {
		entry.Hide()
	}
}

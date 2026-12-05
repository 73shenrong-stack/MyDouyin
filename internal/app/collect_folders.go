package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

type collectFolderChoice struct {
	folder  dy.CollectFolder
	checked bool
}

type collectFolderMenu struct {
	slot                   *slot
	hoverUntil, leaveUntil time.Time
	hoverUsed, open        bool
	loading, saving        bool
	choices                []collectFolderChoice
	loadErr                error
	saveError              string
	newOpen, creating      bool
	name                   string
	public                 bool
	createError            string
}

func (a *app) collectFolderPicker(c *ui.Context, anchor ui.Element, s *slot, active bool) {
	if !active || a.shareOpen || a.moreOpen || a.loginOpen {
		a.collectFolders = nil
		return
	}
	onAnchor := anchor.Hovered()
	m := a.collectFolders
	if m == nil {
		if !onAnchor || s.saving {
			return
		}
		m = &collectFolderMenu{slot: s}
		a.collectFolders = m
	}
	now := c.Now()
	if !onAnchor {
		m.hoverUntil, m.hoverUsed = time.Time{}, false
	} else if !m.open && !m.hoverUsed && !m.saving && !m.creating && !s.saving {
		if m.hoverUntil.IsZero() {
			m.hoverUntil = now.Add(600 * time.Millisecond)
		}
		if wait := m.hoverUntil.Sub(now); wait > 0 {
			c.After(wait)
		} else {
			m.open, m.hoverUsed = true, true
			m.choices, m.loadErr, m.saveError = nil, nil, ""
			m.newOpen = false
			if a.signedIn && !m.loading {
				m.loading = true
				client := a.c
				go func() {
					folders, err := client.CollectFolders()
					a.post(func() {
						m.loading, m.loadErr = false, err
						m.choices = make([]collectFolderChoice, len(folders))
						for i, folder := range folders {
							m.choices[i].folder = folder
						}
					})
				}()
			}
		}
	}

	hasSelection := false
	panel := ui.PopoverBase(c.Key("collect-folders"), anchor, &m.open, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorCenter, ui.AnchorRight).Margin(0, 34, 0, 0).
			Width(276).Padding(12).Gap(8).Radius(12).Background(vid.popover).
			Border(1, vid.hairline).Shadow(0, 8, 24, -4, ui.RGBA(0, 0, 0, 0.35)).
			Role(ui.RoleDialog).Label("Favorites folders")
		if m.newOpen {
			a.collectFolderCreateForm(c, m)
			return
		}
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "Choose folder").Grow(1).FontSize(14).FontWeight(600).TextColor(vid.text)
			if a.signedIn && !errors.Is(m.loadErr, dy.ErrNeedLogin) {
				b := menuItem(c, iconPlus, "New").Disabled(m.loading || m.loadErr != nil || m.saving || m.creating)
				if b.Clicked() {
					m.newOpen, m.name, m.public, m.createError = true, "", true, ""
					c.Invalidate()
				}
			}
		})
		status := ""
		switch {
		case !a.signedIn || errors.Is(m.loadErr, dy.ErrNeedLogin):
			if menuItem(c, iconStar, "Log in to Douyin to choose a folder").Clicked() {
				m.open = false
				if a.signedIn {
					a.recheckLogin("Read folders")
				} else {
					a.openActiveLogin()
				}
			}
			return
		case m.loading:
			status = "Reading folders…"
		case m.loadErr != nil:
			status = "Failed to read. Move away and hover again to retry"
		case len(m.choices) == 0:
			status = "No self-made folders yet"
		default:
			ui.Scroll(c.Key("folders")).Height(float32(min(len(m.choices), 4)*44 - 4)).Gap(4).FocusGroup(ui.Vertical).Children(func() {
				for i := range m.choices {
					a.collectFolderRow(c, &m.choices[i], m.saving || s.saving)
				}
			})
		}
		if status != "" {
			ui.Text(c, status).FontSize(12).TextColor(vid.muted)
		}
		if m.saveError != "" {
			ui.Text(c, m.saveError).FontSize(12).TextColor(vid.text).MaxLines(2)
		}
		selected := m.selected()
		hasSelection = len(selected) > 0
		if collectFolderSubmit(c.Key("save"), onOff(m.saving, "Saving…", "Save"),
			m.loading || m.loadErr != nil || m.saving || s.saving || len(selected) == 0 && s.v.Saved) {
			a.collectInto(m, selected)
		}
	})
	if !m.open || onAnchor || panel.Hovered() || m.newOpen || m.saving || m.saveError != "" || hasSelection {
		m.leaveUntil = time.Time{}
	} else if m.leaveUntil.IsZero() {
		m.leaveUntil = now.Add(240 * time.Millisecond)
		c.After(m.leaveUntil.Sub(now))
	} else if wait := m.leaveUntil.Sub(now); wait > 0 {
		c.After(wait)
	} else {
		m.open = false
		c.Invalidate()
	}
}

func (a *app) collectFolderRow(c *ui.Context, choice *collectFolderChoice, disabled bool) {
	f := choice.folder
	row := ui.CheckboxBase(c.Key(f.ID), &choice.checked).Label(f.Name).Disabled(disabled).
		Height(40).PaddingX(8).Gap(8).Radius(7).AlignItems(ui.Center)
	row.Background(onOff(row.Hovered() || row.FocusVisible(), vid.press, vid.raised)).Children(func() {
		ui.Box(c).Size(26, 26).Radius(5).Clip().Background(vid.hover).Center().Children(func() {
			if len(f.Cover.URLs) != 0 {
				if cover := a.img.getSized(f.Cover.URLs[0], thumbEdge); cover != nil {
					ui.Image(c, cover).Fill().Fit(ui.Cover)
					return
				}
			}
			ui.Icon(c, iconFolder).Size(15, 15).TextColor(vid.muted)
		})
		ui.Text(c, f.Name).FontSize(13).TextColor(vid.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		ink := onOff(choice.checked, vid.accent, vid.muted)
		ui.Box(c).Size(17, 17).Radius(4).Center().Border(1, ink).Background(onOff(choice.checked, ink, ui.Transparent)).Children(func() {
			if choice.checked {
				ui.Icon(c, iconCheck).Size(12, 12).TextColor(white)
			}
		})
	})
}

func (m *collectFolderMenu) selected() []dy.CollectFolder {
	var folders []dy.CollectFolder
	for _, choice := range m.choices {
		if choice.checked {
			folders = append(folders, choice.folder)
		}
	}
	return folders
}

func collectFolderSubmit(c *ui.Context, label string, disabled bool) bool {
	b := ui.ButtonBase(c).Label(label).Disabled(disabled).Height(36).Radius(8).Center().
		Background(onOff(disabled, vid.raised, vid.accent))
	b.Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(onOff(disabled, vid.muted, white))
	})
	return b.Clicked()
}

func (a *app) collectFolderCreateForm(c *ui.Context, m *collectFolderMenu) {
	ui.Text(c, "New folder").FontSize(14).FontWeight(600).TextColor(vid.text)
	ui.TextInputBase(c.Key("folder-name"), &m.name).AutoFocus().Disabled(m.creating).
		Label("Folder name").Placeholder("Enter a folder name (up to 15 characters)").MaxLength(15).
		Height(36).PaddingX(8).Radius(7).Background(vid.raised).TextColor(vid.text).PlaceholderColor(vid.muted)
	ui.Row(c).Height(32).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Make public").Grow(1).FontSize(13).TextColor(vid.text)
		ui.Switch(c.Key("folder-public"), &m.public).Label("Public folder toggle").Disabled(m.creating)
	})
	if m.createError != "" {
		ui.Text(c, m.createError).FontSize(12).TextColor(vid.text).MaxLines(2)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if menuItem(c, iconClose, "Cancel").Disabled(m.creating).Clicked() {
			m.newOpen = false
			c.Invalidate()
		}
		ui.Column(c).Grow(1).Children(func() {
			name := strings.TrimSpace(m.name)
			if !collectFolderSubmit(c.Key("create"), onOff(m.creating, "Creating…", "Confirm"), name == "" || m.creating) {
				return
			}
			m.creating, m.createError = true, ""
			client, public := a.c, m.public
			go func() {
				folder, err := client.CreateCollectFolder(name, public)
				a.post(func() {
					m.creating = false
					if err != nil {
						m.createError = "Creation failed. Reopen the menu to confirm, then try again"
						if errors.Is(err, dy.ErrNeedLogin) {
							a.recheckLogin("New folder")
						}
						return
					}
					m.choices = append([]collectFolderChoice{{folder: folder, checked: true}}, m.choices...)
					m.loadErr, m.newOpen = nil, false
				})
			}()
		})
	})
}

func (a *app) collectInto(m *collectFolderMenu, folders []dy.CollectFolder) {
	s := m.slot
	if s.saving {
		return
	}
	s.saving, m.saving, m.saveError = true, true, ""
	client, v := a.c, s.v
	go func() {
		saved := v.Saved
		var saveErr, folderErr error
		if !saved {
			saveErr = client.SetSaved(v.ID, v.AwemeType, true)
			saved = saveErr == nil
		}
		var added int
		var failed []string
		if saved {
			ids := make([]string, len(folders))
			for i, folder := range folders {
				ids[i] = folder.ID
			}
			for _, folder := range folders {
				if !errors.Is(folderErr, dy.ErrNeedLogin) {
					folderErr = client.PutInCollectFolder(v.ID, folder, ids)
				}
				if folderErr != nil {
					failed = append(failed, folder.Name)
				} else {
					added++
				}
			}
		}
		a.post(func() {
			s.saving, m.saving = false, false
			if saved && !v.Saved {
				s.v.Saved = true
				s.v.Collects++
			}
			switch {
			case errors.Is(saveErr, dy.ErrNeedLogin) || errors.Is(folderErr, dy.ErrNeedLogin):
				a.recheckLogin("Save folder")
			case saveErr != nil:
				m.saveError = "Saving failed. You can retry"
			case len(failed) > 0:
				m.saveError = "Post was saved, but could not be added to \"" + strings.Join(failed, ", ") + "\""
				if added > 0 {
					m.saveError = fmt.Sprintf("Added to %d folders, could not add to \"%s\"", added, strings.Join(failed, ", "))
				}
			default:
				m.open = false
				switch len(folders) {
				case 0:
					a.toast = "Saved"
				case 1:
					a.toast = "Saved to \"" + folders[0].Name + "\""
				default:
					a.toast = fmt.Sprintf("Saved to %d folders", added)
				}
			}
			if (!m.open || a.collectFolders != m) && m.saveError != "" {
				a.toast = m.saveError
			}
		})
	}()
}

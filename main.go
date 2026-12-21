package main

import (
	"log"
	"runtime"

	"ftpgo/internal/model"
	"ftpgo/internal/service"
	"ftpgo/internal/version"

	"github.com/egoist/mygo"
)

func main() {
	container, err := service.NewAppContainer("")
	if err != nil {
		log.Fatalf("init ftpgo container: %v", err)
	}

	updateService := service.NewUpdateService(container)

	mygo.Bind(
		service.NewSiteService(container),
		service.NewSessionService(container),
		service.NewLocalFSService(),
		service.NewTransferService(container),
		service.NewEditorService(container),
		service.NewAppService(container),
		updateService,
	)

	// Touch package-level events so `mygo generate` discovers all of them reliably.
	_ = service.EventTransferProgress
	_ = service.EventTransferConflict
	_ = service.EventSessionState
	_ = service.EventSessionHostKey
	_ = service.EventLogEntry
	_ = service.EventLogBatch
	_ = service.EventDirLoadProgress
	_ = service.EventFileDrop
	_ = service.EventMenuAction
	_ = service.EventUpdateStatus
	_ = service.EventUpdateNotify

	mygo.App.WhenReady(func() {
		cfg, _ := container.Settings.Load()
		w, h := cfg.WindowBounds.Width, cfg.WindowBounds.Height
		if w < 900 {
			w = 1280
		}
		if h < 600 {
			h = 820
		}

		winOpts := mygo.WindowOptions{
			Title:           "FtpGo",
			Width:           w,
			Height:          h,
			MinWidth:        900,
			MinHeight:       600,
			BackgroundColor: "light-dark(#f8fafc, #0f172a)",
			StateKey:        "main",
			URL:             "/",
		}
		if cfg.WindowBounds.Saved {
			winOpts.X = cfg.WindowBounds.X
			winOpts.Y = cfg.WindowBounds.Y
		}

		win := mygo.NewWindow(winOpts)
		container.SetWindow(win)

		// The update handshake is answered only once the container, its services
		// and the IPC layer are ready: that is what "healthy" means for a
		// freshly installed version (design Q113).
		if err := container.Updates.MarkReady(version.Version); err != nil {
			log.Printf("update state reconciliation failed: %v", err)
		}
		container.Updates.Cleanup()
		updateService.StartBackgroundChecks()

		switch cfg.Theme {
		case "light":
			mygo.Theme.SetSource(mygo.ThemeLight)
		case "dark":
			mygo.Theme.SetSource(mygo.ThemeDark)
		default:
			mygo.Theme.SetSource(mygo.ThemeSystem)
		}

		emitAction := func(action string) {
			_ = service.EventMenuAction.Emit(win, service.MenuActionEvent{Action: action})
		}

		buildMenu := func(lang string) {
			m := buildAppMenu(lang, emitAction, container)
			if runtime.GOOS == "darwin" {
				mygo.App.SetMenu(m)
			} else {
				win.SetMenu(m)
			}
		}
		container.OnRebuildUI = buildMenu
		buildMenu(cfg.Language)

		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if e == nil || len(e.Paths) == 0 {
				return
			}
			_ = service.EventFileDrop.Emit(win, service.FileDropPayload{
				Paths: e.Paths,
				X:     e.X,
				Y:     e.Y,
			})
		})

		saveBounds := func() {
			b := win.Bounds()
			if b.Width >= 480 && b.Height >= 360 {
				cur, err := container.Settings.Load()
				if err == nil {
					cur.WindowBounds = model.WindowBounds{
						Width:  b.Width,
						Height: b.Height,
						X:      b.X,
						Y:      b.Y,
						Saved:  true,
					}
					_ = container.Settings.Save(cur)
				}
			}
		}

		confirmActiveTransfers := func(lang string) bool {
			if container.IsUpdating() || container.Transfer.ActiveCount() == 0 {
				return true
			}
			msg := "仍有传输任务正在进行，确定要退出 FtpGo 吗？"
			detail := "未完成的传输任务将在下次支持断点续传时保留记录。"
			buttons := []string{"取消", "仍然退出"}
			if lang == "en-US" {
				msg = "Active transfers are still running. Quit FtpGo?"
				detail = "Ongoing transfers will be interrupted."
				buttons = []string{"Cancel", "Quit"}
			}
			res, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent:             win,
				Type:               mygo.MessageWarning,
				Message:            msg,
				Detail:             detail,
				Buttons:            buttons,
				DestructiveButtons: []int{1},
			})
			if err != nil {
				return true
			}
			return res.Button == 1
		}

		win.OnClose(func(e *mygo.CloseEvent) {
			cur, _ := container.Settings.Load()
			if !confirmActiveTransfers(cur.Language) {
				e.PreventDefault()
				return
			}
			saveBounds()
		})

		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			if !e.SessionEnding {
				cur, _ := container.Settings.Load()
				if !confirmActiveTransfers(cur.Language) {
					e.PreventDefault()
					return
				}
			}
			saveBounds()
			updateService.StopBackgroundChecks()
			container.Shutdown()
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func buildAppMenu(lang string, emitAction func(string), container *service.AppContainer) *mygo.Menu {
	en := lang == "en-US"
	tr := func(zh, enStr string) string {
		if en {
			return enStr
		}
		return zh
	}

	items := []*mygo.MenuItem{}
	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{
			Label: "FtpGo",
			Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleAbout},
				mygo.Separator(),
				{
					Label:       tr("偏好设置...", "Settings..."),
					Accelerator: "CmdOrCtrl+,",
					Click:       func(*mygo.MenuItem, *mygo.Window) { emitAction("open-settings") },
				},
				mygo.Separator(),
				{Role: mygo.RoleHide},
				{Role: mygo.RoleHideOthers},
				{Role: mygo.RoleQuit},
			},
		})
	}

	items = append(items,
		&mygo.MenuItem{
			Label: tr("文件", "File"),
			Submenu: []*mygo.MenuItem{
				{
					Label:       tr("新建连接标签", "New Connection Tab"),
					Accelerator: "CmdOrCtrl+T",
					Click:       func(*mygo.MenuItem, *mygo.Window) { emitAction("new-tab") },
				},
				{
					Label: tr("新建站点...", "New Site..."),
					Click: func(*mygo.MenuItem, *mygo.Window) { emitAction("new-site") },
				},
				mygo.Separator(),
				{
					Label: tr("导入站点配置...", "Import Sites..."),
					Click: func(*mygo.MenuItem, *mygo.Window) { emitAction("import-sites") },
				},
				{
					Label: tr("导出站点配置...", "Export Sites..."),
					Click: func(*mygo.MenuItem, *mygo.Window) { emitAction("export-sites") },
				},
				mygo.Separator(),
				{
					Label:       tr("关闭标签页", "Close Tab"),
					Accelerator: "CmdOrCtrl+W",
					Click:       func(*mygo.MenuItem, *mygo.Window) { emitAction("close-tab") },
				},
			},
		},
		&mygo.MenuItem{Role: mygo.RoleEditMenu},
		&mygo.MenuItem{
			Label: tr("视图", "View"),
			Submenu: []*mygo.MenuItem{
				{
					Label:       tr("切换连接侧边栏", "Toggle Sidebar"),
					Accelerator: "CmdOrCtrl+B",
					Click:       func(*mygo.MenuItem, *mygo.Window) { emitAction("toggle-sidebar") },
				},
				{
					Label:       tr("切换双栏 / 单栏", "Toggle Dual / Single Pane"),
					Accelerator: "CmdOrCtrl+\\",
					Click:       func(*mygo.MenuItem, *mygo.Window) { emitAction("toggle-view-mode") },
				},
				{
					Label:       tr("切换底部队列抽屉", "Toggle Transfer Drawer"),
					Accelerator: "CmdOrCtrl+J",
					Click:       func(*mygo.MenuItem, *mygo.Window) { emitAction("toggle-drawer") },
				},
				mygo.Separator(),
				{
					Label:       tr("刷新当前目录", "Refresh"),
					Accelerator: "CmdOrCtrl+R",
					Click:       func(*mygo.MenuItem, *mygo.Window) { emitAction("refresh") },
				},
			},
		},
		&mygo.MenuItem{
			Label: tr("传输", "Transfer"),
			Submenu: []*mygo.MenuItem{
				{
					Label: tr("全部暂停", "Pause All"),
					Click: func(*mygo.MenuItem, *mygo.Window) { container.Transfer.PauseAll() },
				},
				{
					Label: tr("全部继续", "Resume All"),
					Click: func(*mygo.MenuItem, *mygo.Window) { container.Transfer.ResumeAll() },
				},
				mygo.Separator(),
				{
					Label: tr("清空已完成记录", "Clear Finished"),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						container.Transfer.ClearFinished()
						emitAction("refresh-transfers")
					},
				},
			},
		},
	)

	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleWindowMenu})
	}
	items = append(items, &mygo.MenuItem{
		Label: tr("帮助", "Help"),
		Submenu: []*mygo.MenuItem{
			{
				Label: tr("关于 FtpGo 与运行环境...", "About FtpGo & Environment..."),
				Click: func(*mygo.MenuItem, *mygo.Window) { emitAction("open-settings") },
			},
		},
	})
	return mygo.NewMenu(items)
}

package service

import (
	"runtime"

	"ftpgo/internal/model"
	"ftpgo/internal/version"

	"github.com/egoist/mygo"
)

type AppInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	GoVersion string `json:"goVersion"`
	DataDir   string `json:"dataDir"`
}

type FilePickerOptions struct {
	Title       string   `json:"title"`
	Multiple    bool     `json:"multiple"`
	Directories bool     `json:"directories"`
	Extensions  []string `json:"extensions"`
	FilterName  string   `json:"filterName"`
}

type SavePickerOptions struct {
	Title       string `json:"title"`
	DefaultName string `json:"defaultName"`
}

type AppService struct {
	app *AppContainer
}

func NewAppService(app *AppContainer) *AppService {
	return &AppService{app: app}
}

func (a *AppService) GetSettings() (model.AppSettings, error) {
	return a.app.Settings.Load()
}

func (a *AppService) UpdateSettings(cfg model.AppSettings) (model.AppSettings, error) {
	if err := a.app.Settings.Save(cfg); err != nil {
		return model.AppSettings{}, err
	}
	a.app.Transfer.SetDefaultMaxConcurrency(cfg.MaxConcurrency)
	if a.app.Updates != nil {
		a.app.Updates.SetIgnoredVersion(cfg.UpdateIgnoredVersion)
	}
	if a.app.Window() != nil {
		applyThemeSource(cfg.Theme)
	}
	if a.app.OnRebuildUI != nil {
		a.app.OnRebuildUI(cfg.Language)
	}
	return a.app.Settings.Load()
}

func (a *AppService) SetTheme(theme string) (model.AppSettings, error) {
	cfg, err := a.app.Settings.Load()
	if err != nil {
		return model.AppSettings{}, err
	}
	cfg.Theme = theme
	return a.UpdateSettings(cfg)
}

func (a *AppService) SetLanguage(lang string) (model.AppSettings, error) {
	cfg, err := a.app.Settings.Load()
	if err != nil {
		return model.AppSettings{}, err
	}
	cfg.Language = lang
	return a.UpdateSettings(cfg)
}

func (a *AppService) GetAppInfo() AppInfo {
	return AppInfo{
		Name:      "FtpGo",
		Version:   version.Display(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		GoVersion: runtime.Version(),
		DataDir:   a.app.DataDir,
	}
}

func (a *AppService) PickFiles(opts FilePickerOptions) ([]string, error) {
	var filters []mygo.FileFilter
	if len(opts.Extensions) > 0 {
		name := opts.FilterName
		if name == "" {
			name = "Files"
		}
		filters = []mygo.FileFilter{{Name: name, Extensions: opts.Extensions}}
	}
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    a.app.Window(),
		Title:     opts.Title,
		Multiple:  opts.Multiple,
		Directory: opts.Directories,
		Filters:   filters,
	})
}

func (a *AppService) PickDirectory(title string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    a.app.Window(),
		Title:     title,
		Directory: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (a *AppService) PickSavePath(opts SavePickerOptions) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      a.app.Window(),
		Title:       opts.Title,
		DefaultPath: opts.DefaultName,
	})
}

func applyThemeSource(theme string) {
	switch theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

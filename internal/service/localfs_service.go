package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"ftpgo/internal/model"
)

type LocalFSService struct{}

func NewLocalFSService() *LocalFSService {
	return &LocalFSService{}
}

func (l *LocalFSService) GetHomeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/", err
	}
	return home, nil
}

func resolveDownloadsDir(home string) string {
	if runtime.GOOS == "linux" {
		if envDir := strings.TrimSpace(os.Getenv("XDG_DOWNLOAD_DIR")); envDir != "" {
			return filepath.Clean(envDir)
		}
		if raw, err := os.ReadFile(filepath.Join(home, ".config", "user-dirs.dirs")); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				line = strings.TrimSpace(line)
				if !strings.HasPrefix(line, "XDG_DOWNLOAD_DIR=") {
					continue
				}
				val := strings.TrimPrefix(line, "XDG_DOWNLOAD_DIR=")
				val = strings.Trim(val, `"'`)
				val = strings.ReplaceAll(val, "$HOME", home)
				val = strings.ReplaceAll(val, "${HOME}", home)
				if val != "" {
					return filepath.Clean(val)
				}
			}
		}
	}
	return filepath.Join(home, "Downloads")
}

// DefaultDownloadsDir returns the OS Downloads directory, creating it if missing or falling back to home.
func DefaultDownloadsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/", err
	}
	downloads := resolveDownloadsDir(home)
	if info, statErr := os.Stat(downloads); statErr == nil {
		if info.IsDir() {
			return downloads, nil
		}
		return home, nil
	}
	if mkErr := os.MkdirAll(downloads, 0o755); mkErr == nil {
		return downloads, nil
	}
	return home, nil
}

func (l *LocalFSService) GetDownloadsDir() (string, error) {
	return DefaultDownloadsDir()
}

func (l *LocalFSService) GetDrivesOrRoots() ([]string, error) {
	if runtime.GOOS != "windows" {
		return []string{"/"}, nil
	}
	var drives []string
	for c := 'A'; c <= 'Z'; c++ {
		p := string(c) + `:\`
		if _, err := os.Stat(p); err == nil {
			drives = append(drives, p)
		}
	}
	if len(drives) == 0 {
		drives = []string{`C:\`}
	}
	return drives, nil
}

func (l *LocalFSService) ListLocalDir(dirPath string) ([]model.Entry, error) {
	if dirPath == "" {
		var err error
		dirPath, err = l.GetHomeDir()
		if err != nil {
			return nil, err
		}
	}
	dirPath = filepath.Clean(dirPath)
	items, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}

	entries := make([]model.Entry, 0, len(items))
	for _, it := range items {
		info, err := it.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(dirPath, it.Name())
		isDir := it.IsDir()
		isLink := info.Mode()&os.ModeSymlink != 0
		if isLink {
			if st, statErr := os.Stat(full); statErr == nil {
				isDir = st.IsDir()
			}
		}
		entries = append(entries, model.Entry{
			Name:    it.Name(),
			Path:    full,
			IsDir:   isDir,
			IsLink:  isLink,
			Size:    info.Size(),
			ModTime: info.ModTime(),
			Mode:    fmt.Sprintf("%04o", info.Mode().Perm()),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries, nil
}

func (l *LocalFSService) Mkdir(dirPath string) error {
	return os.MkdirAll(filepath.Clean(dirPath), 0o755)
}

func (l *LocalFSService) CreateFile(filePath string) error {
	p := filepath.Clean(filePath)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

func (l *LocalFSService) Rename(oldPath, newPath string) error {
	return os.Rename(filepath.Clean(oldPath), filepath.Clean(newPath))
}

func (l *LocalFSService) Delete(paths []string) error {
	for _, p := range paths {
		if err := os.RemoveAll(filepath.Clean(p)); err != nil {
			return err
		}
	}
	return nil
}

func (l *LocalFSService) OpenInOS(targetPath string) error {
	p := filepath.Clean(targetPath)
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", p).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", p).Start()
	default:
		return exec.Command("xdg-open", p).Start()
	}
}

func (l *LocalFSService) RevealInFileManager(targetPath string) error {
	p := filepath.Clean(targetPath)
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", p).Start()
	case "windows":
		return exec.Command("explorer", "/select,", p).Start()
	default:
		return exec.Command("xdg-open", filepath.Dir(p)).Start()
	}
}

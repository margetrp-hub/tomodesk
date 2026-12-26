package clientpaths

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

func HomeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

func LocalAppDataRoot() string {
	if v := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		if h := HomeDir(); h != "" {
			return filepath.Join(h, "AppData", "Local")
		}
	}
	return ""
}

func ClaudeSettingsPath() string {
	return filepath.Join(HomeDir(), ".claude", "settings.json")
}

func CodexHomeDir() string {
	if d := strings.TrimSpace(os.Getenv("CODEX_HOME")); d != "" {
		return d
	}
	return filepath.Join(HomeDir(), ".codex")
}

func GeminiDir() string {
	return filepath.Join(HomeDir(), ".gemini")
}

func OpenCodeConfigPath() string {
	return filepath.Join(HomeDir(), ".config", "opencode", "opencode.json")
}

func DSHHomeDir() string {
	if d := strings.TrimSpace(os.Getenv("DSH_HOME")); d != "" {
		return d
	}
	return filepath.Join(HomeDir(), ".dsh")
}

func MagpieProvidersPath() string {
	return filepath.Join(HomeDir(), ".config", "magpie", "providers.json")
}

func PiAgentDir() string {
	if d := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_DIR")); d != "" {
		return d
	}
	return filepath.Join(HomeDir(), ".pi", "agent")
}

func NisooDataDir() string {
	if env := strings.TrimSpace(os.Getenv("NISOO_DATA_DIR")); env != "" {
		return env
	}
	if env := strings.TrimSpace(os.Getenv("ERDAI_DATA_DIR")); env != "" {
		return env
	}
	prefer := func(nisooDir, legacyDir string) string {
		if fsutil.Exists(nisooDir) {
			return nisooDir
		}
		if fsutil.Exists(legacyDir) {
			return legacyDir
		}
		return nisooDir
	}
	switch runtime.GOOS {
	case "windows":
		if local := LocalAppDataRoot(); local != "" {
			return prefer(filepath.Join(local, "Nisoo"), filepath.Join(local, "ErDai"))
		}
	case "darwin":
		if h := HomeDir(); h != "" {
			sup := filepath.Join(h, "Library", "Application Support")
			return prefer(filepath.Join(sup, "Nisoo"), filepath.Join(sup, "ErDai"))
		}
	default:
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			return prefer(filepath.Join(xdg, "nisoo"), filepath.Join(xdg, "erdai"))
		}
		if h := HomeDir(); h != "" {
			share := filepath.Join(h, ".local", "share")
			return prefer(filepath.Join(share, "nisoo"), filepath.Join(share, "erdai"))
		}
	}
	return filepath.Join(sysutil.AppDataDir(), "Nisoo")
}

func NisooManagedCredentialsPath() string {
	return filepath.Join(NisooDataDir(), "managed-credentials.env")
}

func NisooProviderConfigPath() string {
	return filepath.Join(NisooDataDir(), "ohlao-provider.json")
}

func CherryUserDataDir() string {
	switch runtime.GOOS {
	case "darwin":
		if h := HomeDir(); h != "" {
			return filepath.Join(h, "Library", "Application Support", "CherryStudio")
		}
	default:
		if ad := strings.TrimSpace(sysutil.AppDataDir()); ad != "" {
			return filepath.Join(ad, "CherryStudio")
		}
	}
	return filepath.Join(HomeDir(), ".config", "CherryStudio")
}

func ChatboxConfigPath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_CHATBOX_CONFIG")); custom != "" {
		return custom
	}
	return filepath.Join(sysutil.AppDataDir(), "xyz.chatboxapp.app", "config.json")
}

func ZedConfigDir() string {
	if env := strings.TrimSpace(os.Getenv("AG_ZED_CONFIG_DIR")); env != "" {
		return env
	}
	if runtime.GOOS == "windows" {
		if ad := strings.TrimSpace(sysutil.AppDataDir()); ad != "" {
			return filepath.Join(ad, "Zed")
		}
	}
	return filepath.Join(HomeDir(), ".config", "zed")
}

func ZedSettingsPath() string {
	return filepath.Join(ZedConfigDir(), "settings.json")
}

func ZedEnvFilePath() string {
	if env := strings.TrimSpace(os.Getenv("AG_ZED_CONFIG_DIR")); env != "" {
		return filepath.Join(env, ".ohlao.env")
	}
	return filepath.Join(HomeDir(), ".config", "zed", ".ohlao.env")
}

func RooCodeProfilePath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_ROO_PROFILE_PATH")); custom != "" {
		return custom
	}
	if root := strings.TrimSpace(os.Getenv("AG_OHLAO_HOME")); root != "" {
		return filepath.Join(root, "profiles", "roo-code-provider.json")
	}
	return filepath.Join(HomeDir(), ".ohlao", "profiles", "roo-code-provider.json")
}

func OpenClawHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("OPENCLAW_HOME")); env != "" {
		return env
	}
	return filepath.Join(HomeDir(), ".openclaw")
}

func OpenClawConfigPath() string {
	return filepath.Join(OpenClawHomeDir(), "openclaw.json")
}

func DroidHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("FACTORY_HOME")); env != "" {
		return env
	}
	return filepath.Join(HomeDir(), ".factory")
}

func DroidSettingsPath() string {
	return filepath.Join(DroidHomeDir(), "settings.json")
}

func QwenHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("QWEN_HOME")); env != "" {
		return env
	}
	return filepath.Join(HomeDir(), ".qwen")
}

func QwenSettingsPath() string {
	return filepath.Join(QwenHomeDir(), "settings.json")
}

func CodeBuddyConfigDir() string {
	if env := strings.TrimSpace(os.Getenv("CODEBUDDY_CONFIG_DIR")); env != "" {
		return env
	}
	return filepath.Join(HomeDir(), ".codebuddy")
}

func CodeBuddyModelsPath() string {
	return filepath.Join(CodeBuddyConfigDir(), "models.json")
}

func KimiHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("KIMI_HOME")); env != "" {
		return env
	}
	return filepath.Join(HomeDir(), ".kimi")
}

func KimiConfigPath() string {
	return filepath.Join(KimiHomeDir(), "config.toml")
}

func AiderConfigPath() string {
	if env := strings.TrimSpace(os.Getenv("AIDER_CONF_PATH")); env != "" {
		return env
	}
	return filepath.Join(HomeDir(), ".aider.conf.yml")
}

func HasBackup(p string) bool {
	return fsutil.Exists(fsutil.BackupPath(p))
}

func BackupOnce(p string) error {
	if !fsutil.Exists(p) || HasBackup(p) {
		return nil
	}
	in, err := os.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(fsutil.BackupPath(p), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func BackupOnce0600(p string) error {
	if !fsutil.Exists(p) || HasBackup(p) {
		return nil
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(fsutil.BackupPath(p), raw, 0o600)
}

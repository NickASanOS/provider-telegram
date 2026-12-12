package config

type TelegramConfig struct {
	AppID       int      // api_id from my.telegram.org/apps
	AppHash     string   // api_hash from my.telegram.org/apps
	Phone       string   // international format, used only for the first sign-in
	Password    string   // optional 2FA password
	Chats       []string // usernames to show; empty lists every dialog
	BufferMB    int      // megabytes buffered before playback starts; 0 uses 1
	SessionFile string   // session path; empty uses ~/.local/share/cliamp/telegram.session
}

// IsSet reports whether the application credentials are present.
func (t TelegramConfig) IsSet() bool { return t.AppID != 0 && t.AppHash != "" }

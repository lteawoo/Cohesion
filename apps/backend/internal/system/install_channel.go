package system

import (
	"strings"

	"taeu.kr/cohesion/internal/config"
)

const (
	InstallChannelEnv      = config.InstallChannelEnv
	InstallChannelDirect   = "direct"
	InstallChannelHomebrew = "homebrew"
	InstallChannelPackage  = "package"
	InstallChannelSystemd  = "systemd"
	InstallChannelDocker   = config.DockerInstallChannel
)

func ParseInstallChannel(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case InstallChannelDirect:
		return InstallChannelDirect, true
	case InstallChannelHomebrew:
		return InstallChannelHomebrew, true
	case InstallChannelPackage:
		return InstallChannelPackage, true
	case InstallChannelSystemd:
		return InstallChannelSystemd, true
	case InstallChannelDocker:
		return InstallChannelDocker, true
	default:
		return "", false
	}
}

func NormalizeInstallChannel(raw string) string {
	if channel, ok := ParseInstallChannel(raw); ok {
		return channel
	}
	return InstallChannelDirect
}

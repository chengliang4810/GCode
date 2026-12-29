package service

import (
	"errors"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/relay"
	"gcode/internal/remote"
)

func ErrorMessage(language string, err error) string {
	var message string
	var target contracts.TargetError
	var refusal *relay.HandshakeError
	switch {
	case errors.As(err, &target):
		message = string(target)
	case errors.As(err, &refusal):
		switch refusal.Code {
		case relay.CodeRelayPassword:
			message = "Enter or update the relay access password."
		case relay.CodeUnauthorized:
			message = "The relay rejected this device's credential. Pair the device again."
		case relay.CodeHostOffline:
			message = "The host is offline. Wait for it to reconnect to the relay."
		case relay.CodeUnknownHost:
			message = "The relay could not find this host. Check the host ID."
		case relay.CodeTooManyStreams:
			message = "This device has reached its relay connection limit. Wait a moment and try again."
		case relay.CodeTooManyPairs:
			message = "Another pairing is in progress or the limit was reached. Try again in a minute."
		case relay.CodeScopeDenied:
			message = "This device does not have permission for this action."
		default:
			return ""
		}
	case errors.Is(err, contracts.ErrQueueChanged):
		message = contracts.ErrQueueChanged.Error()
	case errors.Is(err, contracts.ErrRunChanged):
		message = contracts.ErrRunChanged.Error()
	case errors.Is(err, remote.ErrPairingCode):
		message = "The pairing code is invalid or expired. Get a new code from the host."
	case errors.Is(err, remote.ErrUnauthorized):
		message = "The host rejected this device's credential. Pair the device again."
	case errors.Is(err, remote.ErrScope):
		message = "This device does not have permission for this action."
	case errors.Is(err, remote.ErrRateLimited):
		message = "Too many requests. Try again later."
	case errors.Is(err, remote.ErrProtocol):
		message = "The host and client use different protocol versions. Update the older app."
	case errors.Is(err, remote.ErrCommandOutcomeUnknown):
		message = "Check the result on the host before trying again."
	case errors.Is(err, contracts.ErrDirectoryBrowseBusy):
		message = "The host is busy reading folders. Try again shortly."
	case errors.Is(err, contracts.ErrQuestionClosed):
		message = "This question is closed."
	case errors.Is(err, contracts.ErrProviderConfigurationChanged):
		message = "Provider settings changed on the host. Reopen the editor and try again."
	case errors.Is(err, contracts.ErrSettingsChanged):
		message = "Settings changed elsewhere. Review the latest settings and try again."
	default:
		return ""
	}
	return i18n.In(language, message)
}

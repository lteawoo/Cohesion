package libraryindex

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

// ThumbnailFailure is the bounded, localizable diagnostic stored with failed jobs.
// Renderers may wrap it alongside a private cause. Only the code crosses the API.
type ThumbnailFailure string

const (
	FailureToolMissing      ThumbnailFailure = "toolMissing"
	FailureToolIncompatible ThumbnailFailure = "toolIncompatible"
	FailureUnsupported      ThumbnailFailure = "unsupported"
	FailureTooLarge         ThumbnailFailure = "tooLarge"
	FailureReadDenied       ThumbnailFailure = "readDenied"
	FailureTimeout          ThumbnailFailure = "timeout"
	FailureDecodeFailed     ThumbnailFailure = "decodeFailed"
	FailureUnknown          ThumbnailFailure = "unknown"
)

func (f ThumbnailFailure) Error() string { return string(f) }

func (f ThumbnailFailure) safe() ThumbnailFailure {
	switch f {
	case FailureToolMissing, FailureToolIncompatible, FailureUnsupported, FailureTooLarge, FailureReadDenied, FailureTimeout, FailureDecodeFailed:
		return f
	default:
		return FailureUnknown
	}
}

func thumbnailFailure(err error) ThumbnailFailure {
	var code ThumbnailFailure
	switch {
	case errors.As(err, &code):
		return code.safe()
	case errors.Is(err, context.DeadlineExceeded):
		return FailureTimeout
	case errors.Is(err, os.ErrPermission):
		return FailureReadDenied
	case errors.Is(err, exec.ErrNotFound):
		return FailureToolMissing
	case errors.Is(err, ErrUnsupportedThumbnail):
		return FailureUnsupported
	case err == nil:
		return FailureDecodeFailed // renderer returned an empty image
	default:
		return FailureUnknown
	}
}

func (f ThumbnailFailure) retryable() bool {
	switch f {
	case FailureToolMissing, FailureToolIncompatible, FailureUnsupported, FailureTooLarge, FailureReadDenied:
		return false
	default:
		return true
	}
}

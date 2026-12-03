package handler

import (
	"errors"
	"image"
	"io"
	"os"
	"testing"

	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/web"
)

func TestPhotoThumbnailFailureReasons(t *testing.T) {
	for _, v := range []struct {
		input *web.Error
		code  libraryindex.ThumbnailFailure
	}{
		{&web.Error{Code: 413}, libraryindex.FailureTooLarge},
		{&web.Error{Code: 415, Err: image.ErrFormat}, libraryindex.FailureUnsupported},
		{&web.Error{Code: 415, Err: io.ErrUnexpectedEOF}, libraryindex.FailureDecodeFailed},
	} {
		got := photoDecodeError(v.input)
		if !errors.Is(got, v.code) || !errors.Is(got, libraryindex.ErrUnsupportedThumbnail) {
			t.Fatal(got)
		}
	}
	denied := &os.PathError{Op: "read", Path: "/private/file", Err: os.ErrPermission}
	if err := photoDecodeError(&web.Error{Code: 415, Err: denied}); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
}

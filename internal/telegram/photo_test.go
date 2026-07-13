package telegram

import (
	"context"
	"errors"
	"testing"
)

type fakeFileAPI struct {
	file File
	data []byte
	err  error
}

func (f fakeFileAPI) GetFile(context.Context, string) (File, error) { return f.file, f.err }
func (f fakeFileAPI) DownloadFile(context.Context, string, int64) ([]byte, error) {
	return f.data, f.err
}

func TestDownloadPhoto(t *testing.T) {
	jpeg := append([]byte{0xff, 0xd8, 0xff, 0xe0}, make([]byte, 20)...)
	data, mimeType, err := downloadPhoto(context.Background(), fakeFileAPI{file: File{FilePath: "a.jpg"}, data: jpeg}, PhotoSize{FileID: "id"}, 100)
	if err != nil || len(data) == 0 || mimeType != "image/jpeg" {
		t.Fatalf("downloadPhoto() = %d bytes, %q, %v", len(data), mimeType, err)
	}
}

func TestDownloadPhotoRejectsDeclaredOversize(t *testing.T) {
	_, _, err := downloadPhoto(context.Background(), fakeFileAPI{}, PhotoSize{FileSize: 101}, 100)
	if !errors.Is(err, errImageTooLarge) {
		t.Fatalf("downloadPhoto() error = %v", err)
	}
}

func TestDownloadPhotoRejectsUnsupportedContent(t *testing.T) {
	_, _, err := downloadPhoto(context.Background(), fakeFileAPI{file: File{FilePath: "a"}, data: []byte("plain text")}, PhotoSize{}, 100)
	if !errors.Is(err, errUnsupportedImage) {
		t.Fatalf("downloadPhoto() error = %v", err)
	}
}

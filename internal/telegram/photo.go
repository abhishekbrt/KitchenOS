package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

var (
	errImageTooLarge    = errors.New("Telegram image is too large")
	errUnsupportedImage = errors.New("Telegram image type is unsupported")
)

type fileAPI interface {
	GetFile(ctx context.Context, fileID string) (File, error)
	DownloadFile(ctx context.Context, filePath string, maxBytes int64) ([]byte, error)
}

func downloadPhoto(ctx context.Context, api fileAPI, photo PhotoSize, maxBytes int64) ([]byte, string, error) {
	if photo.FileSize > maxBytes {
		return nil, "", errImageTooLarge
	}
	file, err := api.GetFile(ctx, photo.FileID)
	if err != nil {
		return nil, "", fmt.Errorf("get Telegram photo: %w", err)
	}
	if file.FileSize > maxBytes {
		return nil, "", errImageTooLarge
	}
	data, err := api.DownloadFile(ctx, file.FilePath, maxBytes)
	if err != nil {
		return nil, "", fmt.Errorf("download Telegram photo: %w", err)
	}
	mimeType := http.DetectContentType(data)
	switch mimeType {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return data, mimeType, nil
	default:
		return nil, "", fmt.Errorf("%w: %s", errUnsupportedImage, mimeType)
	}
}

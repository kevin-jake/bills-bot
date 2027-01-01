package web

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

const (
	maxLogoBytes = 2 << 20
	// maxUploadBytes is where reading an upload stops. It is well past a logo's limit, so that
	// a photo straight from a phone is read to its end and answered with a sentence.
	maxUploadBytes = 16 << 20
)

var (
	errNoLogo   = errors.New("choose an image first")
	errLogoType = errors.New("a logo has to be a PNG, JPEG, WebP or GIF image")
	errLogoSize = errors.New("that image is too large; a logo can be up to 2 MB")
)

// logoType returns the type of an image a logo may be, going by its bytes alone.
func logoType(image []byte) (string, error) {
	switch kind := http.DetectContentType(image); kind {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return kind, nil
	}
	return "", errLogoType
}

// logoDir is the directory holding one image per Bill, each named by the Bill's id alone.
type logoDir string

// logoURLs is where the logo of each Bill that has one is served, by Bill id.
type logoURLs map[int64]string

func (d logoDir) path(billID int64) string {
	return filepath.Join(string(d), strconv.FormatInt(billID, 10))
}

// all reads which Bills have a logo. Each URL carries when the file was written, so a new
// upload is a new URL and the old image can be cached for good.
func (d logoDir) all() (logoURLs, error) {
	entries, err := os.ReadDir(string(d))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list logos: %w", err)
	}
	urls := logoURLs{}
	for _, entry := range entries {
		billID, err := strconv.ParseInt(entry.Name(), 10, 64)
		if err != nil {
			continue // an upload still being written
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed since the directory was read
		}
		if err != nil {
			return nil, fmt.Errorf("list logos: %w", err)
		}
		urls[billID] = fmt.Sprintf("/bills/%d/logo?v=%d", billID, info.ModTime().UnixNano())
	}
	return urls, nil
}

// save writes a Bill's logo beside its final name and then renames it, so that nobody is ever
// served half an image.
func (d logoDir) save(billID int64, image []byte) error {
	if err := os.MkdirAll(string(d), 0o755); err != nil {
		return fmt.Errorf("save logo: %w", err)
	}
	file, err := os.CreateTemp(string(d), "upload-")
	if err != nil {
		return fmt.Errorf("save logo: %w", err)
	}
	_, err = file.Write(image)
	err = errors.Join(err, file.Close())
	if err == nil {
		err = os.Rename(file.Name(), d.path(billID))
	}
	if err != nil {
		os.Remove(file.Name())
		return fmt.Errorf("save logo: %w", err)
	}
	return nil
}

// remove deletes a Bill's logo, if it has one.
func (d logoDir) remove(billID int64) error {
	if err := os.Remove(d.path(billID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove logo: %w", err)
	}
	return nil
}

// logo serves the image itself.
func (s *server) logo(w http.ResponseWriter, r *http.Request) {
	billID, err := pathBill(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	image, err := os.ReadFile(s.logos.path(billID))
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	var kind string
	if err == nil {
		kind, err = logoType(image)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(image))
}

func (s *server) saveLogo(r *http.Request, bill domain.Bill) error {
	if bill.Archived {
		return tracker.ErrBillArchived
	}
	file, header, err := r.FormFile("logo")
	if tooLarge := new(http.MaxBytesError); errors.As(err, &tooLarge) {
		return errLogoSize
	}
	if err != nil || header.Size == 0 {
		return errNoLogo
	}
	defer file.Close()
	if header.Size > maxLogoBytes {
		return errLogoSize
	}
	image, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	if _, err := logoType(image); err != nil {
		return err
	}
	return s.logos.save(bill.ID, image)
}

func (s *server) removeLogo(_ *http.Request, bill domain.Bill) error {
	if bill.Archived {
		return tracker.ErrBillArchived
	}
	return s.logos.remove(bill.ID)
}

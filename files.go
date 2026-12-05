package telegrambot

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/httpclient"
)

// InputFile is a file to send: one to upload from a path or from memory, or
// one Telegram fetches by URL or already has under a file ID. Put it in
// [Params] as the value of a file parameter, such as "photo".
type InputFile struct {
	path   string
	data   []byte
	name   string
	url    string
	fileID string
}

// FilePath uploads the file at path. A relative path is read from the
// application's base path.
func FilePath(path string) InputFile { return InputFile{path: path} }

// FileData uploads data under the file name name.
func FileData(data []byte, name string) InputFile { return InputFile{data: data, name: name} }

// FileURL lets Telegram download the file from url.
func FileURL(url string) InputFile { return InputFile{url: url} }

// FileID sends a file Telegram already has, by its file ID.
func FileID(id string) InputFile { return InputFile{fileID: id} }

// As returns a copy of f uploaded under another file name.
func (f InputFile) As(name string) InputFile {
	f.name = name

	return f
}

func (f InputFile) uploads() bool { return f.path != "" || f.data != nil }

func (f InputFile) reference() string {
	if f.url != "" {
		return f.url
	}

	return f.fileID
}

func (f InputFile) check() error {
	if !f.uploads() && f.reference() == "" {
		return errors.New("the InputFile is empty: make it with FilePath, FileData, FileURL or FileID")
	}
	if f.data != nil && f.name == "" {
		return errors.New("a file uploaded from memory needs a name")
	}

	return nil
}

func (f InputFile) attachment() httpclient.Attachment {
	if f.path == "" {
		return httpclient.AttachData(f.data, f.name)
	}
	attachment := httpclient.AttachFile(f.path)
	if f.name != "" {
		attachment = attachment.As(f.name)
	}

	return attachment
}

// MarshalJSON encodes a file Telegram fetches as its URL or ID. A file that
// uploads can't be encoded on its own: put it in [Params].
func (f InputFile) MarshalJSON() ([]byte, error) {
	if f.uploads() {
		return nil, errors.New("telegram: an InputFile that uploads has to be a value in Params")
	}
	if f.reference() == "" {
		return nil, errors.New("telegram: the InputFile is empty")
	}

	return json.Marshal(f.reference())
}

func asFile(value any) (InputFile, bool) {
	switch f := value.(type) {
	case InputFile:
		return f, true
	case *InputFile:
		if f != nil {
			return *f, true
		}
	}

	return InputFile{}, false
}

// ErrLocalFile is the error of [Bot.DownloadFile] for a path on the disk of
// a local Bot API server.
var ErrLocalFile = errors.New("telegram: the file is on the local Bot API server's disk, so read it from there")

// DownloadFile downloads a file the bot received, by the FilePath that
// [Bot.GetFile] returns. The download URL holds the token, so the package
// builds it only on the way out, as for other calls. The whole file is
// read into memory, and Telegram's servers serve files of up to 20 MB.
//
// A local Bot API server started with --local answers getFile with an
// absolute path on its own disk, which it doesn't serve. DownloadFile then
// fails with [ErrLocalFile]: read the file from that path, on a disk the
// application shares with the server.
func (b *Bot) DownloadFile(ctx context.Context, filePath string) ([]byte, error) {
	if b.err != nil {
		return nil, b.err
	}
	if strings.HasPrefix(filePath, "/") {
		return nil, fmt.Errorf("%w: %s", ErrLocalFile, b.redactText(filePath))
	}
	if filePath == "" || strings.Contains(filePath, "..") {
		return nil, fmt.Errorf("telegram: %q isn't a file path from getFile", b.redactText(filePath))
	}

	res, err := b.client().Timeout(2*time.Minute).Get(b.context(ctx), b.tg.cfg.BaseURL+"/file/bot/"+filePath)
	if status, ok := errors.AsType[*httpclient.StatusError](err); ok && status.Response != nil {
		res, err = status.Response, nil
	}
	if err != nil {
		return nil, b.redact(err)
	}
	if !res.Successful() {
		return nil, &Error{Bot: b.name, Method: "downloadFile", Code: res.Status, Description: http.StatusText(res.Status)}
	}

	return res.Body, nil
}

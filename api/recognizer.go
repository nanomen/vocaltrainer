package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type recognizer struct {
	base   *url.URL
	client *http.Client
}

func newRecognizer(address string) (*recognizer, error) {
	c := &recognizer{client: &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if address == "" {
		return c, nil
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("TOMUSICSCORE_URL должен быть базовым HTTP(S)-адресом сервиса.")
	}
	c.base = u
	return c, nil
}

type recognitionError struct {
	status     int
	message    string
	retryAfter string
}

func (e *recognitionError) Error() string { return e.message }

func writeImportError(w http.ResponseWriter, err error) {
	var serviceErr *recognitionError
	var limit *http.MaxBytesError
	switch {
	case errors.As(err, &serviceErr):
		if serviceErr.retryAfter != "" {
			w.Header().Set("Retry-After", serviceErr.retryAfter)
		}
		fail(w, serviceErr.status, serviceErr.message)
	case errors.Is(err, errFileSize), errors.As(err, &limit):
		fail(w, 413, errFileSize.Error())
	case errors.Is(err, context.Canceled):
		return
	case errors.Is(err, context.DeadlineExceeded):
		fail(w, 504, "Истекло время ожидания распознавания.")
	default:
		fail(w, 422, err.Error())
	}
}

type recognitionJob struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Warning string `json:"warning"`
	Error   string `json:"error"`
	Files   []struct {
		Format string `json:"format"`
		Name   string `json:"name"`
	} `json:"files"`
}

var validJobID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var errServiceReply = &recognitionError{status: 502, message: "Некорректный ответ сервиса распознавания."}

func (c *recognizer) request(ctx context.Context, method, route string, body io.Reader, contentType string, size int64) (*http.Response, error) {
	if c.base == nil {
		return nil, &recognitionError{status: 503, message: "Сервис распознавания не подключён. Можно загрузить MIDI."}
	}
	u := c.base.JoinPath(route)
	if method == http.MethodPost {
		u.RawQuery = "format=musicxml"
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, errServiceReply
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
		req.ContentLength = size
	}
	res, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &recognitionError{status: 503, message: "Не удалось связаться с сервисом распознавания."}
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return res, nil
	}
	defer res.Body.Close()
	var msg struct{ Error string }
	_ = json.NewDecoder(io.LimitReader(res.Body, 16<<10)).Decode(&msg)
	switch res.StatusCode {
	case 400, 404, 410, 413, 415, 422, 429:
		if msg.Error == "" {
			msg.Error = "Сервис распознавания отклонил запрос."
		}
		return nil, &recognitionError{res.StatusCode, msg.Error, res.Header.Get("Retry-After")}
	default:
		return nil, &recognitionError{status: 502, message: fmt.Sprintf("Сервис распознавания вернул HTTP %d.", res.StatusCode)}
	}
}

func decodeJob(res *http.Response) (recognitionJob, error) {
	defer res.Body.Close()
	var j recognitionJob
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&j); err != nil || !validJobID.MatchString(j.ID) {
		return j, errServiceReply
	}
	return j, nil
}

func (c *recognizer) submit(ctx context.Context, src io.Reader, ext string) (string, error) {
	if c.base == nil {
		return "", &recognitionError{status: 503, message: "Для импорта нот подключите tomusicscore. Можно загрузить MIDI."}
	}
	// Validate the complete upload before creating a remote job. Spool to
	// disk so concurrent singers do not each hold a 12 MiB score in RAM.
	f, err := os.CreateTemp("", "vocaltrainer-upload-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	form := multipart.NewWriter(f)
	part, err := form.CreateFormFile("file", "score"+ext)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(part, io.LimitReader(src, maxUpload+1))
	if err != nil {
		return "", err
	}
	if n > maxUpload {
		return "", errFileSize
	}
	if err = form.Close(); err != nil {
		return "", err
	}
	size, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		return "", err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	res, err := c.request(ctx, "POST", "v1/jobs", io.LimitReader(f, size), form.FormDataContentType(), size)
	if err != nil {
		return "", err
	}
	j, err := decodeJob(res)
	return j.ID, err
}

func (c *recognizer) result(ctx context.Context, id string) (Score, string, error) {
	var s Score
	if !validJobID.MatchString(id) {
		return s, "", &recognitionError{status: 404, message: "Задание не найдено."}
	}
	route := "v1/jobs/" + id
	res, err := c.request(ctx, "GET", route, nil, "", 0)
	if err != nil {
		return s, "", err
	}
	j, err := decodeJob(res)
	if err != nil || j.ID != id {
		return s, "", errServiceReply
	}
	switch j.Status {
	case "queued", "processing":
		return s, j.Status, nil
	case "failed":
		if j.Error == "" {
			j.Error = "Не удалось распознать ноты."
		}
		return s, "", &recognitionError{status: 422, message: j.Error}
	case "done":
	default:
		return s, "", errServiceReply
	}
	dir, err := os.MkdirTemp("", "vocaltrainer-result-*")
	if err != nil {
		return s, "", err
	}
	defer os.RemoveAll(dir)
	var paths []string
	remaining := int64(maxXMLBytes)
	for _, f := range j.Files {
		if f.Format != "musicxml" {
			continue
		}
		if filepath.Base(f.Name) != f.Name || !strings.HasSuffix(f.Name, ".musicxml") {
			return s, "", errServiceReply
		}
		dst := filepath.Join(dir, fmt.Sprintf("movement-%04d.musicxml", len(paths)+1))
		n, err := c.download(ctx, route+"/files/"+url.PathEscape(f.Name), dst, remaining)
		if err != nil {
			return s, "", err
		}
		remaining -= n
		paths = append(paths, dst)
	}
	if len(paths) == 0 {
		return s, "", errServiceReply
	}
	s, err = readExports(ctx, paths)
	if err != nil && !errors.Is(err, errLargeScore) && ctx.Err() == nil {
		log.Printf("MusicXML: %v", err)
		return s, "", errNotation
	}
	if j.Warning != "" {
		s.Warnings = append(s.Warnings, j.Warning)
	}
	s.Source = "Ноты"
	s.Composer = "Загруженная партитура"
	return s, "done", err
}

func (c *recognizer) download(ctx context.Context, route, path string, remaining int64) (int64, error) {
	res, err := c.request(ctx, "GET", route, nil, "", 0)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.ContentLength > remaining {
		return 0, errLargeScore
	}
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, remaining+1))
	closeErr := f.Close()
	if err != nil {
		return n, err
	}
	if n > remaining {
		return n, errLargeScore
	}
	return n, closeErr
}

func (c *recognizer) wait(ctx context.Context, id string) (Score, error) {
	for {
		s, status, err := c.result(ctx, id)
		if err != nil || status == "done" {
			return s, err
		}
		select {
		case <-ctx.Done():
			return s, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (c *recognizer) poll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s, status, err := c.result(r.Context(), r.PathValue("id"))
	if err != nil {
		writeImportError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if status != "done" {
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]string{"status": status})
		return
	}
	json.NewEncoder(w).Encode(s)
}

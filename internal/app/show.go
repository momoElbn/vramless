package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/momoElbn/vramless/internal/private"
	"github.com/momoElbn/vramless/internal/remote"
)

// ---- pictures, videos and pages in an answer (D94). An agent writes
// ![what it is](path), and the window shows the file. What is shown runs nothing
// of the app's: a page is in a frame of its own, without network and without the
// app's cookie.

// shownPolicy is for the files themselves. The sandbox makes a page a stranger
// to the app, also when it is opened by itself.
const shownPolicy = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' data: blob:; style-src 'unsafe-inline' data:; " +
	"img-src data: blob:; media-src data: blob:; font-src data:; worker-src blob:; form-action 'none'; base-uri 'none'; frame-ancestors 'self'"

// shownDir is where agents put what they show and isn't part of the project.
func shownDir(dir string) string { return filepath.Join(dir, "shown") }

// showingFile is the text that tells opencode's agents about it.
func showingFile(dir string) string { return filepath.Join(dir, "showing.md") }

// showing is that text.
func showing(dir string) string {
	return "# Showing files in an answer\n\n" +
		"The person reads your answer in an app that shows pictures (png, jpg, gif, webp, avif, svg), videos (mp4, webm) and web pages (html) in it. " +
		"Write `![what it is](path)` on a line of its own, outside of code, with the file's absolute path or its path inside the project.\n\n" +
		"- Do it when the person asks to see something, or when you made something to look at: a chart, a diagram, a screenshot, a page. Otherwise answer in words.\n" +
		"- Make what you show with code: write an SVG or an HTML file, or use a program that is installed. You have no model that makes photos or videos; say so when one is asked for.\n" +
		"- What isn't part of the project goes in a new folder in `" + shownDir(dir) + "`, named after the work. Files elsewhere outside the project aren't shown.\n" +
		"- A page is shown without network: its styles, scripts and data are in the one file, and its pictures are `data:` addresses. The app is dark.\n"
}

// asking tells them how the person runs a command that the agent can't (D98).
// Antigravity's agents aren't told: in their tasks it isn't there.
const asking = "\n# Commands that need the person\n\n" +
	"When a command needs the person, such as signing in with `aws sso login`, ask them to send it to you as a message that begins with `! `, for example `! aws sso login`. " +
	"It runs in this task's folder, on the computer you work on, and you see what it said with their next message. It can't ask them anything while it runs: one that does needs the app's terminal.\n"

// writeShowing makes the folder and the text.
func writeShowing(dir string) error {
	if err := private.MkdirAll(shownDir(dir)); err != nil {
		return err
	}
	return os.WriteFile(showingFile(dir), []byte(showing(dir)+asking), 0o600)
}

// withInstructions adds a file of instructions to the settings that opencode
// gets in its environment. It reads those of the person's own settings too.
func withInstructions(environ []string, file string) []string {
	rest, inline, ok := inlineOf(environ)
	if !ok {
		return environ
	}
	files, _ := inline["instructions"].([]any)
	if _, own := inline["instructions"]; own && files == nil {
		return environ // in a form this doesn't know
	}
	inline["instructions"] = append(files, file)
	return withInline(environ, rest, inline)
}

// showHandler answers POST {"dir","path"} with where the window finds a file that
// the agent in dir shows → {"url","kind"}: an image, a video or a page. With
// "reveal" the file is shown in the system's file manager instead.
func (s *server) showHandler(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dir, Path string
		Reveal    bool
	}
	if !readJSON(w, r, &in) || !s.folderOK(w, in.Dir) {
		return
	}
	file, err := s.shownFile(in.Dir, in.Path)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if in.Reveal {
		if atTheHost(w, r, "Look at the file") {
			return
		}
		if err := s.reveal(file); err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	info, err := os.Stat(file)
	if err != nil {
		writeError(w, http.StatusNotFound, errors.New("the file isn't there"))
		return
	}
	kind, _, _ := strings.Cut(shownType(file), "/")
	if kind == "text" {
		kind = "page"
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"kind": kind,
		// A file that changed has another address, and is read again.
		"url": remote.ShownPath + s.shownSign(file) + "/" + base64.RawURLEncoding.EncodeToString([]byte(file)) + "?v=" + strconv.FormatInt(info.ModTime().UnixNano(), 36),
	})
}

func shownType(file string) string {
	return remote.ShownTypes[strings.ToLower(filepath.Ext(file))]
}

// shownSign is what makes the address of a file one that only this server gives
// out. A video's player and a page's frame don't always send the cookie.
func (s *server) shownSign(file string) string {
	h := hmac.New(sha256.New, []byte(s.session))
	h.Write([]byte("shown\x00" + file))
	return hex.EncodeToString(h.Sum(nil))
}

// shownHandler sends a file that showHandler gave out.
func (s *server) shownHandler(w http.ResponseWriter, r *http.Request) {
	sign, coded, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, remote.ShownPath), "/")
	name, err := base64.RawURLEncoding.DecodeString(coded)
	file := string(name)
	if err != nil || !hmac.Equal([]byte(sign), []byte(s.shownSign(file))) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(file) //nolint:gosec // G304: an address that showHandler signed
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", shownType(file))
	http.ServeContent(w, r, "", info.ModTime(), f) // a video is asked for in parts
}

// shownFile finds what an agent means by path. Only the project, the task's copy
// of it, the folder for it and the temporary one are looked in: words that an
// agent read somewhere don't make the window open any file there is.
func (s *server) shownFile(dir, path string) (string, error) {
	path = strings.TrimSpace(path)
	if rest, ok := strings.CutPrefix(path, "file://"); ok {
		path = rest
		if runtime.GOOS == "windows" {
			path = strings.TrimPrefix(path, "/")
		}
	}
	names := []string{path}
	if plain, err := url.PathUnescape(path); err == nil && plain != path {
		names = append(names, plain)
	}
	places := []string{dir, shownDir(s.dir), s.copiesDir(), os.TempDir()}
	if runtime.GOOS != "windows" {
		places = append(places, "/tmp")
	}
	if p, err := s.prefs.load(); err == nil {
		places = append(places, p.Projects...)
	}
	for _, name := range names {
		if shownType(name) == "" {
			return "", errors.New("only pictures, videos and HTML pages are shown")
		}
		if rest, ok := strings.CutPrefix(filepath.ToSlash(name), "~/"); ok {
			name = filepath.Join(homeDir(), rest)
		}
		if strings.HasPrefix(filepath.ToSlash(name), "//") {
			return "", errors.New("files on another computer aren't shown") // Windows would sign in there
		}
		if !filepath.IsAbs(name) {
			name = filepath.Join(dir, name)
		}
		file, err := filepath.EvalSymlinks(name)
		if err != nil {
			continue
		}
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if shownType(file) == "" {
			return "", errors.New("only pictures, videos and HTML pages are shown") // a link to something else
		}
		for _, place := range places {
			if place, err = filepath.EvalSymlinks(place); err != nil {
				continue
			}
			if rel, err := filepath.Rel(place, file); err == nil && filepath.IsLocal(rel) {
				return file, nil
			}
		}
		return "", fmt.Errorf("it is outside the project, and files there aren't shown")
	}
	return "", errors.New("the file isn't there")
}

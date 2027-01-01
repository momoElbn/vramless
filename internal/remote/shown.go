package remote

import "strings"

// ShownPath is where a host has the files that its agents show in their answers.
// They are the only things it sends that aren't data for the page, so the computer
// that shows them gives that path a policy under which a page reaches nothing.
const ShownPath = "/api/app/shown/"

// ShownTypes are the files that can be shown, by the end of their name.
var ShownTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".avif": "image/avif",
	".svg":  "image/svg+xml",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".html": "text/html; charset=utf-8",
	".htm":  "text/html; charset=utf-8",
}

// mayShow reports whether an answer from path may keep its type.
func mayShow(path, kind string) bool {
	if !strings.HasPrefix(path, ShownPath) {
		return false
	}
	for _, t := range ShownTypes {
		if name, _, _ := strings.Cut(t, ";"); name == kind {
			return true
		}
	}
	return false
}

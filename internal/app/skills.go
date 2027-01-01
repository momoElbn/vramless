package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// A skill is a folder with a SKILL.md: a name, when it helps, and what to do.
// opencode finds them in the project (.claude, .opencode and .agents) and in the
// person's home. The app writes only to ~/.agents/skills, which other agents read too.
const (
	skillFile     = "SKILL.md"
	maxSkillName  = 64
	maxSkillAbout = 1024
	maxSkillFiles = 500
	maxSkillBytes = 20 << 20
)

var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// skillHead is the part of a SKILL.md between its two "---" lines.
type skillHead struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

func (h skillHead) check() error {
	switch {
	case len(h.Name) > maxSkillName || !skillName.MatchString(h.Name):
		return fmt.Errorf("a skill's name has small letters, digits and single dashes, not %q", h.Name)
	case strings.TrimSpace(h.Description) == "":
		return fmt.Errorf("the skill %s doesn't say when it helps", h.Name)
	case len(h.Description) > maxSkillAbout:
		return fmt.Errorf("say when the skill %s helps in %d characters at most", h.Name, maxSkillAbout)
	}
	return nil
}

// readSkillHead reads the head of a SKILL.md.
func readSkillHead(data []byte) (h skillHead, err error) {
	data = bytes.ReplaceAll(bytes.TrimPrefix(data, []byte("\ufeff")), []byte("\r\n"), []byte("\n"))
	rest, ok := bytes.CutPrefix(data, []byte("---\n"))
	head, _, closed := bytes.Cut(rest, []byte("\n---"))
	if !ok || !closed {
		return h, errors.New("its " + skillFile + " doesn't start with a name and a description")
	}
	if err := yaml.Unmarshal(head, &h); err != nil {
		return h, fmt.Errorf("its %s can't be read: %w", skillFile, err)
	}
	return h, h.check()
}

// skillsHandler makes a skill, adds the ones of a folder, or shows one in the
// system's file manager. opencode sees a new one without a restart.
func (s *server) skillsHandler(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Description, Text string // a new one
		Folder                  string // where existing ones are
		Show                    string // a SKILL.md
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Show != "" {
		if atTheHost(w, r, "Look at the skill's file") {
			return
		}
		if err := s.showSkill(in.Show); err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var names []string
	var err error
	if in.Folder != "" {
		names, err = s.addSkills(in.Folder)
	} else {
		names, err = []string{in.Name}, s.newSkill(skillHead{Name: in.Name, Description: strings.TrimSpace(in.Description)}, in.Text)
	}
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"names": names})
}

func (s *server) newSkill(h skillHead, text string) error {
	if err := h.check(); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("write what the agent should do")
	}
	head, err := yaml.Marshal(h)
	if err != nil {
		return err
	}
	return s.keepSkill(h.Name, func(root *os.Root) error {
		return root.WriteFile(skillFile, []byte("---\n"+string(head)+"---\n\n"+strings.TrimSpace(text)+"\n"), 0o600)
	})
}

// keepSkill makes the folder of a skill and fills it. One that is there stays
// as it is, and nothing is left of one that couldn't be written.
func (s *server) keepSkill(name string, fill func(*os.Root) error) (err error) {
	if !filepath.IsAbs(s.skillsDir) {
		return errors.New("your home folder isn't known")
	}
	if err := os.MkdirAll(s.skillsDir, 0o700); err != nil {
		return fmt.Errorf("make the folder of the skills: %w", err)
	}
	all, err := os.OpenRoot(s.skillsDir)
	if err != nil {
		return fmt.Errorf("open the folder of the skills: %w", err)
	}
	defer func() { err = errors.Join(err, all.Close()) }()
	if err := all.Mkdir(name, 0o700); errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("you already have a skill named %s", name)
	} else if err != nil {
		return fmt.Errorf("make the skill's folder: %w", err)
	}
	one, err := all.OpenRoot(name)
	if err != nil {
		return errors.Join(err, all.RemoveAll(name))
	}
	if err := errors.Join(fill(one), one.Close()); err != nil {
		return errors.Join(fmt.Errorf("write the skill %s: %w", name, err), all.RemoveAll(name))
	}
	return nil
}

// addSkills copies the skill in dir, or the ones in the folders under it or
// under its "skills" folder, as in a repository of skills.
func (s *server) addSkills(dir string) ([]string, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("choose a folder")
	}
	from := []string{dir}
	if !isFile(filepath.Join(dir, skillFile)) {
		from = nil
		for _, under := range []string{dir, filepath.Join(dir, "skills")} {
			entries, err := os.ReadDir(under)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("read the folder: %w", err)
			}
			for _, e := range entries {
				if e.IsDir() && isFile(filepath.Join(under, e.Name(), skillFile)) {
					from = append(from, filepath.Join(under, e.Name()))
				}
			}
		}
	}
	if len(from) == 0 {
		return nil, errors.New("there is no " + skillFile + " in that folder")
	}
	var names []string
	var failed error
	for _, src := range from {
		name, err := s.addSkill(src)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, failed
	}
	slices.Sort(names)
	return names, nil
}

func isFile(path string) bool {
	st, err := os.Stat(path) //nolint:gosec // G703: only whether it is there, in a folder the person chose
	return err == nil && st.Mode().IsRegular()
}

func (s *server) addSkill(src string) (name string, err error) {
	from, err := os.OpenRoot(src)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", filepath.Base(src), err)
	}
	defer func() { err = errors.Join(err, from.Close()) }()
	about, err := from.ReadFile(skillFile)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", filepath.Base(src), err)
	}
	h, err := readSkillHead(about)
	if err != nil {
		return "", fmt.Errorf("%s wasn't added: %w", filepath.Base(src), err)
	}
	return h.Name, s.keepSkill(h.Name, func(to *os.Root) error {
		files, size := 0, int64(0)
		err := fs.WalkDir(from.FS(), ".", func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case path == "." || path == skillFile:
				return nil
			case d.IsDir() && d.Name() == ".git":
				return fs.SkipDir
			case d.IsDir():
				return to.Mkdir(path, 0o700)
			case !d.Type().IsRegular(): // a link could lead out of the folder
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if files, size = files+1, size+info.Size(); files > maxSkillFiles || size > maxSkillBytes {
				return errors.New("it is too large for a skill")
			}
			return copyInto(to, from, path, info.Mode().Perm()&0o700|0o600)
		})
		if err != nil {
			return err
		}
		return to.WriteFile(skillFile, about, 0o600) // last: opencode reads it as soon as it is there
	})
}

func copyInto(to, from *os.Root, path string, mode fs.FileMode) (err error) {
	in, err := from.Open(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	out, err := to.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// showSkill shows a skill's file in its folder. It never opens the file or the
// folder itself: a project can bring a folder that macOS would run.
func (s *server) showSkill(path string) error {
	if !filepath.IsAbs(path) || filepath.Base(path) != skillFile || !isFile(path) {
		return errors.New("that skill isn't there any more")
	}
	return s.reveal(filepath.Clean(path))
}

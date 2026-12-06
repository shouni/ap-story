package prompts

import (
	"fmt"
	"strings"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-prompt-kit/frontmatter"
	"go.yaml.in/yaml/v3"
)

// ModeInfo is a mode's description, written in the front matter at the head of a prompt template.
//
// The mode name (file name) alone does not say "what the mode does", and the person choosing
// ends up opening the template body. This field lets the template itself carry the form's options
// and the description for agents; the key names match the sister projects'
// mode definitions of the same kind.
//
// Templates without front matter are allowed too (giving a ModeInfo with only Name).
// The description is not forced on template authors; if written, it shows on screen.
type ModeInfo struct {
	// Name is the mode name (the file name without its extension). It is not written in the front matter.
	Name string `yaml:"-"`
	// Direction sums up the mode's direction in a phrase (used as the option label).
	Direction string `yaml:"direction"`
	// UseWhen says when to choose it.
	UseWhen string `yaml:"use_when"`
	// Avoids is what the mode avoids, or what it is not suited for.
	Avoids string `yaml:"avoids"`
	// Category is the display group the options are bundled into (optional).
	Category string `yaml:"category"`

	// The fields below are a script mode's format, declared in the outline template's front
	// matter. They belong to the mode because the template's wording assumes them: a mode
	// written for two characters and one page reads wrong with five characters and eight chapters.
	// A style preset never sets them.

	// Cast lists the character IDs the mode's works may use. Empty means every defined character.
	Cast []string `yaml:"cast"`
	// MaxChapters / MaxPanels cap the chapters of a work and the panels of a chapter.
	// 0 means the deployment's limit (MAX_CHAPTERS / MAX_PANELS_PER_CHAPTER).
	MaxChapters int `yaml:"max_chapters"`
	MaxPanels   int `yaml:"max_panels"`
	// MaxPanelsPerPage caps the panels of one page, at most comic.MaxLayoutPanels. 0 means the
	// deployment's limit (MAX_PANELS_PER_PAGE). A mode drawn as one page sets it to its
	// max_panels, or a chapter longer than the deployment's page is broken onto two pages.
	MaxPanelsPerPage int `yaml:"max_panels_per_page"`
}

// Label returns the text shown for the option.
func (m ModeInfo) Label() string {
	if m.Direction == "" {
		return m.Name
	}
	return m.Name + " — " + m.Direction
}

// Hint returns the text used as the option's supplementary description (the title attribute).
func (m ModeInfo) Hint() string {
	var parts []string
	if m.UseWhen != "" {
		parts = append(parts, "向いている用途: "+m.UseWhen)
	}
	if m.Avoids != "" {
		parts = append(parts, "避けること: "+m.Avoids)
	}
	return strings.Join(parts, " / ")
}

// parseModeInfo reads the front matter into a ModeInfo.
// When the front matter is empty it returns a ModeInfo with only the name.
func parseModeInfo(name, front string) (ModeInfo, error) {
	info := ModeInfo{Name: name}
	if err := frontmatter.Decode(front, &info, yaml.Unmarshal); err != nil {
		return ModeInfo{}, fmt.Errorf("failed to parse the front matter (mode: %s): %w", name, err)
	}
	if info.MaxChapters < 0 || info.MaxPanels < 0 || info.MaxPanelsPerPage < 0 {
		return ModeInfo{}, fmt.Errorf("max_chapters, max_panels and max_panels_per_page must not be negative (mode: %s)", name)
	}
	if info.MaxPanelsPerPage > comic.MaxLayoutPanels {
		return ModeInfo{}, fmt.Errorf("max_panels_per_page %d is over the %d panels one page layout holds (mode: %s)", info.MaxPanelsPerPage, comic.MaxLayoutPanels, name)
	}
	return info, nil
}

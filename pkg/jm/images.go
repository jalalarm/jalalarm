package jm

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Image is what sandboxes of new features are made from: an agent, and a
// container image that replaces the agent's own.
type Image struct {
	Name     string `yaml:"name" json:"name"`
	Agent    string `yaml:"agent" json:"agent"`
	Template string `yaml:"template" json:"template"` // e.g. docker.io/acme/claude:1
}

// StockAgents are the agents sbx has an image for. Their names are images too.
var StockAgents = []string{"claude", "codex", "copilot", "cursor", "devin", "docker-agent", "droid", "kiro", "opencode", "shell"}

// Images are the user's own images, by name.
func (h *Home) Images() ([]Image, error) {
	c, err := h.Config()
	if err != nil {
		return nil, err
	}
	return c.Images, nil
}

// FindImage finds one of the user's images, or the stock one of an agent.
func (h *Home) FindImage(name string) (Image, error) {
	images, err := h.Images()
	if err != nil {
		return Image{}, err
	}
	for _, i := range images {
		if i.Name == name {
			return i, i.check()
		}
	}
	if slices.Contains(StockAgents, name) {
		return Image{Name: name, Agent: name}, nil
	}
	return Image{}, fmt.Errorf("no image %q (list them: jm get image)", name)
}

func (i Image) check() error {
	if err := validName("image", i.Name); err != nil {
		return err
	}
	if slices.Contains(StockAgents, i.Name) {
		return fmt.Errorf("%s is the name of a stock image; choose another", i.Name)
	}
	if !slices.Contains(StockAgents, i.Agent) {
		return fmt.Errorf("image %s: unknown agent %q; use one of %s", i.Name, i.Agent, strings.Join(StockAgents, ", "))
	}
	if i.Template == "" {
		return fmt.Errorf("image %s needs a container image, e.g. docker.io/acme/claude:1", i.Name)
	}
	// sbx wants the registry too. This also keeps out options and paths.
	registry, rest, _ := strings.Cut(i.Template, "/")
	if rest == "" || strings.ContainsAny(i.Template, " \t\r\n") || strings.HasPrefix(registry, "-") || strings.HasPrefix(registry, ".") ||
		!strings.ContainsAny(registry, ".:") && registry != "localhost" {
		return fmt.Errorf("container image %q must start with its registry, e.g. docker.io/acme/claude:1", i.Template)
	}
	return nil
}

// SaveImage adds an image or changes the one of that name; create refuses the
// latter. Existing features keep their sandbox.
func (h *Home) SaveImage(i Image, create bool) error {
	i.Name, i.Template = strings.TrimSpace(i.Name), strings.TrimSpace(i.Template)
	if i.Agent == "" {
		i.Agent = "claude"
	}
	if err := i.check(); err != nil {
		return err
	}
	return h.changeImages(func(all []Image) ([]Image, error) {
		at := slices.IndexFunc(all, func(o Image) bool { return o.Name == i.Name })
		switch {
		case at < 0 && !create:
			return nil, fmt.Errorf("no image %q (list them: jm get image)", i.Name)
		case at < 0:
			all = append(all, i)
			slices.SortFunc(all, func(a, b Image) int { return strings.Compare(a.Name, b.Name) })
		case create:
			return nil, fmt.Errorf("image %s exists (change it: jm set image)", i.Name)
		default:
			all[at] = i
		}
		return all, nil
	})
}

// RemoveImage forgets an image. Features made from it keep their sandbox.
func (h *Home) RemoveImage(name string) error {
	if slices.Contains(StockAgents, name) {
		return errors.New("stock images cannot be deleted")
	}
	return h.changeImages(func(all []Image) ([]Image, error) {
		out := slices.DeleteFunc(all, func(o Image) bool { return o.Name == name })
		if len(out) == len(all) {
			return nil, fmt.Errorf("no image %q (list them: jm get image)", name)
		}
		return out, nil
	})
}

func (h *Home) changeImages(change func([]Image) ([]Image, error)) error {
	unlock, err := h.Lock("config")
	if err != nil {
		return err
	}
	defer unlock()
	c, err := h.Config()
	if err != nil {
		return err
	}
	if c.Images, err = change(c.Images); err != nil {
		return err
	}
	return h.SaveConfig(c)
}

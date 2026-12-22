package cli

import (
	"fmt"
	"strings"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

var imageAliases = []string{"images"}

const imageLong = `An image is a name for an agent plus a container image that
replaces the agent's own, e.g. one with your build tools installed. The container
image must contain the agent; build it from docker/sandbox-templates (see the
Docker Sandboxes docs), or save a sandbox with sbx template save. Write it with
its registry: docker.io/acme/claude:1.`

func imageFlags(c *cobra.Command, i *jm.Image) {
	c.Flags().StringVar(&i.Agent, "agent", "claude", "agent the image has: "+strings.Join(jm.StockAgents, ", "))
	c.Flags().StringVar(&i.Template, "template", "", "container image with its registry, e.g. docker.io/acme/claude:1")
}

func (a *app) createImage() *cobra.Command {
	var i jm.Image
	c := &cobra.Command{
		Use:     "image <name> --template <container image>",
		Aliases: imageAliases,
		Short:   "Create an image: a container image for the sandboxes of new features",
		Long:    "Create an image to make sandboxes from. " + imageLong,
		Example: `  jm create image go --template docker.io/acme/claude-go:1
  jm create feature feature/1 -w shop --image go`,
		Args: needArgs("image name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			if i.Template == "" {
				return usagef(cmd, "missing container image: pass --template <registry/name:tag>")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			i.Name = args[0]
			if err := m.Home.SaveImage(i, true); err != nil {
				return err
			}
			fmt.Println("image", i.Name, "created")
			return nil
		},
	}
	imageFlags(c, &i)
	return c
}

func (a *app) setImage() *cobra.Command {
	var given jm.Image
	c := &cobra.Command{
		Use:     "image <name>",
		Aliases: imageAliases,
		Short:   "Change an image, for features created from now on",
		Long:    "Change an image. Only the flags given change, and existing features keep their\nsandbox. " + imageLong,
		Example: `  jm set image go --template docker.io/acme/claude-go:2`,
		Args:    needArgs("image name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			agent, template := cmd.Flags().Changed("agent"), cmd.Flags().Changed("template")
			if !agent && !template {
				return usagef(cmd, "nothing to change: pass --agent or --template")
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			i, err := m.Home.FindImage(args[0])
			if err != nil {
				return err
			}
			if agent {
				i.Agent = given.Agent
			}
			if template {
				i.Template = given.Template
			}
			if err := m.Home.SaveImage(i, false); err != nil {
				return err
			}
			fmt.Println("image", i.Name, "saved; existing features keep their sandbox")
			return nil
		},
	}
	imageFlags(c, &given)
	return c
}

func (a *app) getImages() *cobra.Command {
	return &cobra.Command{
		Use:     "image [name]",
		Aliases: imageAliases,
		Short:   "List the images sandboxes can be made from",
		Long: `List your images, then the stock image of each agent. jm create feature --image
takes any of these names.`,
		Example: `  jm get image`,
		Args:    optArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			t := newTable("NAME", "AGENT", "CONTAINER IMAGE")
			add := func(i jm.Image) {
				if i.Template == "" {
					i.Template = "<stock>"
				}
				t.add(i.Name, i.Agent, i.Template)
			}
			if len(args) == 1 {
				i, err := m.Home.FindImage(args[0])
				if err != nil {
					return err
				}
				add(i)
				return t.print("")
			}
			images, err := m.Home.Images()
			if err != nil {
				return err
			}
			for _, i := range images {
				add(i)
			}
			for _, n := range jm.StockAgents {
				add(jm.Image{Name: n, Agent: n})
			}
			return t.print("")
		},
	}
}

func (a *app) deleteImage() *cobra.Command {
	return &cobra.Command{
		Use:     "image <name>...",
		Aliases: imageAliases,
		Short:   "Delete images (features made from them keep their sandbox)",
		Long: `Delete images from the list. Features made from them keep their sandbox, and the
container image itself is not touched. Stock images cannot be deleted.`,
		Example: `  jm delete image go`,
		Args:    needArgs("image name..."),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.noScope(cmd); err != nil {
				return err
			}
			m, err := a.manager()
			if err != nil {
				return err
			}
			for _, n := range args {
				if err := m.Home.RemoveImage(n); err != nil {
					return err
				}
				fmt.Println("image", n, "deleted")
			}
			return nil
		},
	}
}

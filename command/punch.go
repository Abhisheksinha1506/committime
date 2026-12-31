package command

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/hashicorp/errwrap"
	"github.com/mattn/go-isatty"
	"github.com/urfave/cli"

	"github.com/Abhisheksinha1506/committime/vcs"
)

type Punch struct {
	*command
}

func NewPunch() *Punch {
	return &Punch{newCommand()}
}

func (c *Punch) Name() string {
	return "punch"
}

func (c *Punch) Description() string {
	return fmt.Sprintf("Writes time to the metadata of the last commit, should be provided in the following format: 6h20m12s")
}

func (c *Punch) Usage() string {
	return "Manually register time spent on the last commit"
}

func (c *Punch) Flags() []cli.Flag {
	return []cli.Flag{
		cli.StringFlag{Name: "source", Value: "", Usage: "attribution source: human or ai"},
	}
}

func (c *Punch) Action() func(ctx *cli.Context) {
	return c.command.Action(c.Run)
}

func (c *Punch) Run(ctx *cli.Context) error {
	dir, err := os.Getwd()
	if err != nil {
		return errwrap.Wrapf("Failed to fetch current working dir: {{err}}", err)
	}

	var input string
	if isatty.IsTerminal(os.Stdin.Fd()) {
		c.Println("Reading input from argument...")
		input = ctx.Args().First()
	} else {
		c.Println("Reading input from Stdin...")
		bytes, err := io.ReadAll(os.Stdin)
		if err != nil {
			return errwrap.Wrapf("Failed to read time from Stdin: {{err}}", err)
		}
		input = string(bytes)
	}

	if input == "" {
		return fmt.Errorf("Please provide the time you spent as the first argument")
	}

	t, err := time.ParseDuration(input)
	if err != nil {
		return errwrap.Wrapf(fmt.Sprintf("Failed to parse provided argument '%s' as a valid duration (e.g 1h2m10s): {{err}}", input), err)
	}

	//write the vcs
	vc, err := vcs.GetVCS(dir)
	if err != nil {
		return errwrap.Wrapf("Failed to setup VCS: {{err}}", err)
	}

	c.Printf("Persisting %s to version control...", t)
	err = persistPunch(vc, t, ctx.String("source"))
	if err != nil {
		return errwrap.Wrapf("Failed to log time into VCS: {{err}}", err)
	}

	c.Println("Done!")
	return nil
}

func persistPunch(vc vcs.VCS, t time.Duration, source string) error {
	switch source {
	case "ai":
		return vc.PersistBreakdown(t, 0, t)
	case "human":
		return vc.PersistBreakdown(t, t, 0)
	case "":
		return vc.Persist(t)
	default:
		return fmt.Errorf("invalid source '%s': must be 'human' or 'ai'", source)
	}
}

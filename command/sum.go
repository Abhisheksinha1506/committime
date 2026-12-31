package command

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/hashicorp/errwrap"
	"github.com/mattn/go-isatty"
	"github.com/urfave/cli"

	"github.com/Abhisheksinha1506/committime/vcs"
)

type Sum struct {
	*command
}

func NewSum() *Sum {
	return &Sum{newCommand()}
}

func (c *Sum) Name() string {
	return "sum"
}

func (c *Sum) Description() string {
	return fmt.Sprintf("Reads time data for a list of commits provided to the command over STDIN. It expects one commit per line and the can be specified in any format that the underlying VCS accepts (refs, hashes, short hashes etc)")
}

func (c *Sum) Usage() string {
	return "Collect time measurements from a series of commits"
}

func (c *Sum) Flags() []cli.Flag {
	return []cli.Flag{}
}

func (c *Sum) Action() func(ctx *cli.Context) {
	return c.command.Action(c.Run)
}

func (c *Sum) Run(ctx *cli.Context) error {
	dir, err := os.Getwd()
	if err != nil {
		return errwrap.Wrapf("Failed to fetch current working dir: {{err}}", err)
	}

	//write the vcs
	vc, err := vcs.GetVCS(dir)
	if err != nil {
		return errwrap.Wrapf("Failed to setup VCS: {{err}}", err)
	}

	//retrieve commits through piped stdin or arguments
	commits := []string{}
	if !isatty.IsTerminal(os.Stdin.Fd()) {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			commits = append(commits, scanner.Text())
		}
		if err := scanner.Err(); err != nil {
			c.Println(err)
		}
	} else {
		if ctx.Args().First() != "" {
			commits = append(commits, ctx.Args().First())
		}
		commits = append(commits, ctx.Args().Tail()...)
	}

	if len(commits) == 0 {
		return fmt.Errorf("Please provide at least one commit through STDIN or as an argument.")
	}

	// Expand a git range like HEAD~5..HEAD when passed as a single argument.
	if len(commits) == 1 && strings.Contains(commits[0], "..") {
		out, err := exec.Command("git", "rev-list", commits[0]).Output()
		if err != nil {
			return errwrap.Wrapf(fmt.Sprintf("Failed to expand commit range '%s': {{err}}", commits[0]), err)
		}
		commits = nil
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			if line := strings.TrimSpace(sc.Text()); line != "" {
				commits = append(commits, line)
			}
		}
	}

	//map time data from the vcs
	list := []vcs.TimeData{}
	for _, c := range commits {
		data, err := vc.Show(c)
		if err != nil {
			if err == vcs.ErrNoCommitTimeData {
				//ignore if a commit has no time attached
				continue
			}

			return errwrap.Wrapf(fmt.Sprintf("Failed to show time notes for '%s': {{err}}", c), err)
		}

		list = append(list, data)
	}

	//reduce to output
	var total, human, ai time.Duration
	for _, data := range list {
		total += data.Total()
		human += data.Human()
		ai += data.AI()
	}

	fmt.Fprintln(os.Stdout, formatSum(total, human, ai))
	return nil
}

func formatSum(total, human, ai time.Duration) string {
	return fmt.Sprintf("total=%s human=%s ai=%s", total, human, ai)
}

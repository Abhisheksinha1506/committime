package command

import (
	"io"
	"log"
	"os"

	"github.com/urfave/cli"
)

type command struct {
	*log.Logger
}

func newCommand() *command {
	return &command{
		log.New(os.Stderr, "committime: ", log.Ltime),
	}
}

func (c *command) Action(fn func(c *cli.Context) error) func(ctx *cli.Context) {
	return func(ctx *cli.Context) {
		if ctx.GlobalBool("silent") {
			c.Logger = log.New(io.Discard, "", 0)
		}

		err := fn(ctx)
		if err != nil {
			c.Fatal(err)
			return
		}
	}
}

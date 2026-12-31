package command

import (
	"os"

	"github.com/urfave/cli"

	"github.com/Abhisheksinha1506/committime/mcp"
)

type MCP struct {
	*command
}

func NewMCP() *MCP {
	return &MCP{newCommand()}
}

func (c *MCP) Name() string {
	return "mcp"
}

func (c *MCP) Description() string {
	return "Starts a stdio Model Context Protocol (MCP) JSON-RPC 2.0 server exposing Timeglass tools."
}

func (c *MCP) Usage() string {
	return "Run stdio MCP server for AI coding assistants"
}

func (c *MCP) Flags() []cli.Flag {
	return []cli.Flag{
		cli.StringFlag{
			Name:  "endpoint",
			Value: "http://127.0.0.1:3838",
			Usage: "committime-daemon HTTP endpoint",
		},
	}
}

func (c *MCP) Action() func(ctx *cli.Context) {
	return c.command.Action(c.Run)
}

func (c *MCP) Run(ctx *cli.Context) error {
	srv := mcp.NewServer(ctx.String("endpoint"), ctx.App.Version)
	return srv.Serve(os.Stdin, os.Stdout)
}

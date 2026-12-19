package cli

import (
	"github.com/mad01/humanizer"
	"github.com/mad01/thismoon/kit/agentdoc/agentcli"
)

func init() {
	rootCmd.AddCommand(agentcli.DocsCommand(humanizer.OperatingDoc, humanizer.Facts()))
}

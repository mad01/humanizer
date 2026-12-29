package cli

import (
	"context"

	"github.com/mad01/humanizer"
	"github.com/mad01/humanizer/internal/selfcheck"
	"github.com/mad01/thismoon/kit/agentdoc/agentcli"
	"github.com/mad01/thismoon/kit/doctor"
)

func init() {
	rootCmd.AddCommand(agentcli.DocsCommand(humanizer.OperatingDoc, humanizer.Facts()))
	rootCmd.AddCommand(agentcli.DoctorCommand(humanizer.Facts(),
		func(context.Context) []doctor.Check { return selfcheck.Checks() }))
}

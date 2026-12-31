package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"
	"github.com/validflow/ccneed-cli/internal/payment"
)

// paymentCommand prints the public pricing-page guide without contacting the service.
//
// Returns:
//
//	A command that emits JSON guidance for payment or subscription.
func paymentCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "payment",
		Aliases: []string{"pay"},
		Short:   "Open the online pricing page for payment or subscription",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(payment.NewGuide())
		},
	}
}

// Package payment prepares the public pricing-page guide without contacting the service.
package payment

const pricingURL = "https://ccneed.ai/pricing"

// Guide is the JSON-safe payment guidance returned by the CLI.
type Guide struct {
	Status      string `json:"status"`
	PricingURL  string `json:"pricing_url"`
	Instruction string `json:"instruction"`
}

// NewGuide creates a guide for the public CCNeed pricing page.
//
// Returns:
//
//	A payment guide that contains no account, checkout, or credential data.
func NewGuide() Guide {
	return Guide{
		Status:      "payment_guide",
		PricingURL:  pricingURL,
		Instruction: "Open the CCNeed pricing page to continue with payment or subscription.",
	}
}

package metrics

import "strings"

// Price is USD per 1M tokens.
type Price struct {
	Input  float64
	Output float64
}

// prices are list prices per 1M tokens, matched by longest model prefix.
// Update them when providers change pricing. The mock price is made up so
// cost metrics have data during local runs.
var prices = map[string]Price{
	"gpt-4o-mini":      {Input: 0.15, Output: 0.60},
	"gpt-4o":           {Input: 2.50, Output: 10.00},
	"gpt-4.1-mini":     {Input: 0.40, Output: 1.60},
	"gpt-4.1":          {Input: 2.00, Output: 8.00},
	"gemini-2.5-flash": {Input: 0.30, Output: 2.50},
	"gemini-2.5-pro":   {Input: 1.25, Output: 10.00},
	"gemini-2.0-flash": {Input: 0.10, Output: 0.40},
	"mock":             {Input: 0.10, Output: 0.40},
}

// Cost returns the USD cost of a request, or 0 for unknown models.
func Cost(model string, promptTokens, completionTokens int) float64 {
	var best Price
	bestLen := -1
	for prefix, p := range prices {
		if strings.HasPrefix(model, prefix) && len(prefix) > bestLen {
			best, bestLen = p, len(prefix)
		}
	}
	return (float64(promptTokens)*best.Input + float64(completionTokens)*best.Output) / 1e6
}

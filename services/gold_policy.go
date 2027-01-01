package services

// Trial terms are versioned separately from a world's enable/disable switches.
// Reopening the same trial must never change the grant identity.
const (
	trialGrantBatch         = "mist-welcome-v1"
	trialGrantCoins   int64 = 4
	seasonGrantBatch        = "mist-season-welcome-v1"
	seasonGrantCoins  int64 = 100
	trialQuoteVersion       = "mist-finish-v1"
	trialFinishCoins  int64 = 2
)

func welcomeCoins(batch string) int64 {
	switch batch {
	case trialGrantBatch:
		return trialGrantCoins
	case seasonGrantBatch:
		return seasonGrantCoins
	default:
		return 0
	}
}

// Called with the server's building code for a construction order. A new
// catalog entry must be reviewed before it can be finished with gold.
func trialFinishType(code string) bool {
	switch code {
	case "wood", "clay", "iron", "crop",
		"sawmill", "brickworks", "foundry", "mill", "bakery",
		"warehouse", "granary", "hide",
		"main", "rally", "wall",
		"market", "embassy", "hall", "hero",
		"barracks", "stable", "workshop", "academy", "smithy":
		return true
	}
	return false
}

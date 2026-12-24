package statefile

import (
	"fmt"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// turnDestination distinguishes the human from a definition member's short name.
type turnDestination struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

func projectReceiptTurnDestinations(receipts []staffing.Receipt) map[string][]turnDestination {
	var saved map[string][]turnDestination
	for _, receipt := range receipts {
		if receipt.TurnDestinations == nil {
			continue
		}
		if saved == nil {
			saved = make(map[string][]turnDestination)
		}
		saved[receipt.Name] = convert(receipt.TurnDestinations, func(destination string) turnDestination {
			if destination == "human" {
				return turnDestination{Kind: "human"}
			}
			return turnDestination{Kind: "member", Name: destination}
		})
	}
	return saved
}

func readReceiptTurnDestinations(receipts []staffing.Receipt, saved map[string][]turnDestination) error {
	for i := range receipts {
		receipt := &receipts[i]
		destinations, exists := saved[receipt.Name]
		if !exists {
			continue
		}
		if destinations == nil {
			return fmt.Errorf("null receipt turn destinations for %q", receipt.Name)
		}
		receipt.TurnDestinations = make([]string, 0, len(destinations))
		for _, destination := range destinations {
			switch destination.Kind {
			case "human":
				if destination.Name != "" {
					return fmt.Errorf("invalid human receipt turn destination for %q", receipt.Name)
				}
				receipt.TurnDestinations = append(receipt.TurnDestinations, "human")
			case "member":
				member, err := domainname.ParseMemberName(destination.Name)
				if err != nil {
					return fmt.Errorf("invalid member receipt turn destination for %q: %w", receipt.Name, err)
				}
				receipt.TurnDestinations = append(receipt.TurnDestinations, member.String())
			default:
				return fmt.Errorf("invalid receipt turn destination kind %q for %q", destination.Kind, receipt.Name)
			}
		}
	}
	return nil
}

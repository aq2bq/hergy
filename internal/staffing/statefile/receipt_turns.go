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
		if receipt.Input.TurnDestinations == nil {
			continue
		}
		if saved == nil {
			saved = make(map[string][]turnDestination)
		}
		saved[receipt.Input.Agent.Member.Name] = convert(receipt.Input.TurnDestinations, func(destination string) turnDestination {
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
		destinations, exists := saved[receipt.Input.Agent.Member.Name]
		if !exists {
			continue
		}
		if destinations == nil {
			return fmt.Errorf("null receipt turn destinations for %q", receipt.Input.Agent.Member.Name)
		}
		receipt.Input.TurnDestinations = make([]string, 0, len(destinations))
		for _, destination := range destinations {
			switch destination.Kind {
			case "human":
				if destination.Name != "" {
					return fmt.Errorf("invalid human receipt turn destination for %q", receipt.Input.Agent.Member.Name)
				}
				receipt.Input.TurnDestinations = append(receipt.Input.TurnDestinations, "human")
			case "member":
				member, err := domainname.ParseMemberName(destination.Name)
				if err != nil {
					return fmt.Errorf("invalid member receipt turn destination for %q: %w", receipt.Input.Agent.Member.Name, err)
				}
				receipt.Input.TurnDestinations = append(receipt.Input.TurnDestinations, member.String())
			default:
				return fmt.Errorf("invalid receipt turn destination kind %q for %q", destination.Kind, receipt.Input.Agent.Member.Name)
			}
		}
	}
	return nil
}

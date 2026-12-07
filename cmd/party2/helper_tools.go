package main

import (
	"context"
	"strconv"
	"strings"

	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/helperquest"
)

// helperToolNumbers lists the open item requests' numbers (system.cgi:1424–1438,
// get_helper_item(3)) for job78's scavenging exclusion.
func helperToolNumbers(repo *database.HelperRepository) func(context.Context) ([]int, error) {
	return func(ctx context.Context) ([]int, error) {
		quests, err := repo.ListUncompleted(ctx)
		if err != nil {
			return nil, err
		}
		numbers := []int{}
		for _, q := range quests {
			if q.Kind != helperquest.KindItem {
				continue
			}
			n, err := strconv.Atoi(strings.TrimPrefix(q.TargetID, "item-"))
			if err != nil {
				return nil, err
			}
			numbers = append(numbers, n)
		}
		return numbers, nil
	}
}

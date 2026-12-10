package service

import "context"

type UserTag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

type UserTagConfig struct {
	UserTag
	Members int64             `json:"members"`
	Rates   map[int64]float64 `json:"rates"`
}

// GetProfileTags loads only memberships belonging to the profile owner.
func (s *UserService) GetProfileTags(ctx context.Context, userID int64) ([]UserTag, error) {
	return userTagsByID(ctx, s.userRepo, userID)
}

func userTagsByID(ctx context.Context, repo UserRepository, userID int64) ([]UserTag, error) {
	reader, ok := repo.(interface {
		TagsByUserIDs(context.Context, []int64) (map[int64][]UserTag, error)
	})
	if !ok {
		return []UserTag{}, nil
	}
	byUser, err := reader.TagsByUserIDs(ctx, []int64{userID})
	if err != nil {
		return nil, err
	}
	if tags := byUser[userID]; tags != nil {
		return tags, nil
	}
	return []UserTag{}, nil
}

type UserTagRepository interface {
	List(context.Context) ([]UserTagConfig, error)
	Delete(ctx context.Context, id int64) error
	Save(ctx context.Context, id int64, name, color string) (UserTag, error)
	SetMembers(ctx context.Context, id int64, users []int64, add bool) error
	SetRate(ctx context.Context, tagID, groupID int64, rate *float64) error
}

// GroupPrice is immutable once attached to a request or a usage row.
type GroupPrice struct {
	Rate    float64 `json:"rate"`
	Source  string  `json:"source"`
	TagID   int64   `json:"tag_id,omitempty"`
	TagName string  `json:"tag_name,omitempty"`
}

type effectiveGroupPriceReader interface {
	EffectiveGroupPrices(ctx context.Context, userID int64, groupIDs ...int64) (map[int64]GroupPrice, error)
}

func effectiveUserRates(ctx context.Context, repo UserGroupRateRepository, userID int64) (map[int64]float64, error) {
	if reader, ok := repo.(effectiveGroupPriceReader); ok {
		prices, err := reader.EffectiveGroupPrices(ctx, userID)
		if err != nil {
			return nil, err
		}
		rates := make(map[int64]float64, len(prices))
		for groupID, p := range prices {
			rates[groupID] = p.Rate
		}
		return rates, nil
	}
	return repo.GetByUserID(ctx, userID)
}

// FreezeGroupPrices reads only the primary and possible fallback groups in one
// database snapshot. The same immutable prices travel with queued billing work.
func (s *APIKeyService) FreezeGroupPrices(ctx context.Context, key *APIKey) error {
	if s == nil || key == nil || key.Group == nil {
		return nil
	}
	reader, ok := s.userGroupRateRepo.(effectiveGroupPriceReader)
	if !ok {
		return nil
	}
	ids := make([]int64, 0, 4)
	for _, group := range []*Group{key.Group, key.FallbackGroup} {
		if group == nil {
			continue
		}
		ids = append(ids, group.ID)
		if group.FallbackGroupIDOnInvalidRequest != nil {
			ids = append(ids, *group.FallbackGroupIDOnInvalidRequest)
		}
	}
	prices, err := reader.EffectiveGroupPrices(ctx, key.UserID, ids...)
	if err != nil {
		return err
	}
	key.groupPrices = prices
	return nil
}

func (k *APIKey) billingGroupPrice() *GroupPrice {
	if k == nil || k.GroupID == nil {
		return nil
	}
	p, ok := k.groupPrices[*k.GroupID]
	if !ok {
		return nil
	}
	return &p
}

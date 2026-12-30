package photoreport

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rms/internal/domain/models"
	"rms/internal/services"
)

// samples are the examples of the instruction by a word of the name of an equipment type.
var samples = []struct{ word, sample string }{
	{"холодильный шкаф", "hs"}, {"морозильный шкаф", "ms"}, {"бонет", "bn"}, {"ларь", "bn"}, {"стеллаж", "st"}, {"стойка", "ps"},
}

func sampleOf(kind string) string {
	kind = strings.ToLower(kind)
	for _, v := range samples {
		if strings.Contains(kind, v.word) {
			return v.sample
		}
	}
	return ""
}

// frames names the photos of an object: the sides of a fridge, the halves of a chest, otherwise «Кадр 1»….
func frames(sample string, n int) []string {
	switch {
	case n == 1 && sample != "":
		return []string{"Целиком"}
	case n == 1:
		return []string{"Один кадр"}
	case n == 2 && (sample == "hs" || sample == "ms"):
		return []string{"Левая сторона", "Правая сторона"}
	case n == 2 && sample == "bn":
		return []string{"Первая половина секций", "Вторая половина секций"}
	}
	out := make([]string, n)
	for i := range out {
		out[i] = "Кадр " + strconv.Itoa(i+1)
	}
	return out
}

func unitItem(u models.PhotoUnit) models.PhotoItem {
	name := u.Name
	if name == "" {
		name = u.Type
		if u.Same > 1 {
			name += " №" + strconv.Itoa(u.No)
		}
	}
	sample := sampleOf(u.Type)
	return models.PhotoItem{ID: "e" + strconv.FormatInt(u.ID, 10), Group: "e", Sample: sample, Name: name, Place: u.Place, Frames: frames(sample, max(1, u.Frames)), PhotoRule: u.PhotoRule}
}

func areaItem(a models.PhotoArea, comment string) models.PhotoItem {
	return models.PhotoItem{ID: "a" + strconv.FormatInt(a.ID, 10), Group: "a", Sample: a.Sample, Name: a.Name, Frames: frames("", a.Frames), Comment: comment, PhotoRule: a.PhotoRule}
}

// Config is «Что снимать»: the areas and what every store shoots.
func (s *Service) Config(ctx context.Context) (models.PhotoConfig, error) {
	return s.config(ctx, s.now().Format(time.DateOnly), "")
}

func (s *Service) config(ctx context.Context, day, store string) (models.PhotoConfig, error) {
	var out models.PhotoConfig
	stores, err := s.storage.PhotoStores(ctx, day, store)
	if err != nil {
		return out, services.PersonnelError(err)
	}
	units, err := s.storage.PhotoUnits(ctx, store)
	if err != nil {
		return out, services.PersonnelError(err)
	}
	if out.Areas, err = s.storage.PhotoAreas(ctx); err != nil {
		return out, services.PersonnelError(err)
	}
	set, err := s.storage.PhotoAreaStores(ctx, store)
	if err != nil {
		return out, services.PersonnelError(err)
	}
	index := map[string]int{}
	out.Stores = make([]models.PhotoStoreConfig, len(stores))
	for i, v := range stores {
		index[v.ID] = i
		out.Stores[i] = models.PhotoStoreConfig{PhotoStore: v, Equipment: []models.PhotoItem{}, On: []int64{}, Comments: map[int64]string{}}
	}
	for _, u := range units {
		if i, ok := index[u.StoreID]; ok {
			out.Stores[i].Equipment = append(out.Stores[i].Equipment, unitItem(u))
		}
	}
	for _, v := range set {
		i, ok := index[v.StoreID]
		if !ok {
			continue
		}
		if *v.On {
			out.Stores[i].On = append(out.Stores[i].On, v.AreaID)
		}
		if *v.Comment != "" {
			out.Stores[i].Comments[v.AreaID] = *v.Comment
		}
	}
	return out, nil
}

// items is what the stores shoot by the settings now: the equipment, then the areas.
func (s *Service) items(ctx context.Context, day, store string) (map[string][]models.PhotoItem, []models.PhotoStore, error) {
	c, err := s.config(ctx, day, store)
	if err != nil {
		return nil, nil, err
	}
	out, stores := map[string][]models.PhotoItem{}, make([]models.PhotoStore, len(c.Stores))
	for i, v := range c.Stores {
		stores[i] = v.PhotoStore
		list := v.Equipment
		on := map[int64]bool{}
		for _, id := range v.On {
			on[id] = true
		}
		for _, a := range c.Areas {
			if on[a.ID] {
				list = append(list, areaItem(a, v.Comments[a.ID]))
			}
		}
		out[v.ID] = list
	}
	return out, stores, nil
}

// SaveArea adds an area (id 0) or changes it for the whole network; the reports sent keep what they had.
func (s *Service) SaveArea(ctx context.Context, id int64, in models.PhotoAreaInput, user int64) (int64, error) {
	in.Hint = strings.TrimSpace(in.Hint)
	if id < 0 || user <= 0 || !text(&in.Name, maxAreaName) || utf8.RuneCountInString(in.Hint) > maxAreaHint || in.Frames < 1 || in.Frames > maxFrames ||
		in.Orient != "" && in.Orient != "v" && in.Orient != "h" || (in.DistFrom == nil) != (in.DistTo == nil) || !validDistance(in.DistFrom) || !validDistance(in.DistTo) ||
		in.DistFrom != nil && *in.DistFrom > *in.DistTo {
		return 0, services.ErrInvalid
	}
	if in.StoreIDs != nil {
		for i, v := range *in.StoreIDs {
			var ok bool
			if (*in.StoreIDs)[i], ok = canonical(v); !ok {
				return 0, services.ErrInvalid
			}
		}
	}
	if id == 0 {
		list, err := s.storage.PhotoAreas(ctx)
		if err != nil {
			return 0, services.PersonnelError(err)
		}
		if len(list) >= maxAreas {
			return 0, services.ErrInvalid
		}
	}
	id, err := s.storage.SavePhotoArea(ctx, id, in, user)
	return id, services.PersonnelError(err)
}

// DeleteArea takes an area with its comments away from all the stores.
func (s *Service) DeleteArea(ctx context.Context, id int64) error {
	if id <= 0 {
		return services.ErrInvalid
	}
	return services.PersonnelError(s.storage.DeletePhotoArea(ctx, id))
}

// SetStores switches the areas at the stores and keeps the comments.
func (s *Service) SetStores(ctx context.Context, list []models.PhotoAreaStore) error {
	if len(list) == 0 || len(list) > maxChanges {
		return services.ErrInvalid
	}
	for i := range list {
		v := &list[i]
		var ok bool
		if v.StoreID, ok = canonical(v.StoreID); !ok || v.AreaID <= 0 || v.On == nil && v.Comment == nil {
			return services.ErrInvalid
		}
		if v.Comment != nil {
			*v.Comment = strings.TrimSpace(*v.Comment)
			if utf8.RuneCountInString(*v.Comment) > maxText {
				return services.ErrInvalid
			}
		}
	}
	return services.PersonnelError(s.storage.SetPhotoAreaStores(ctx, list))
}

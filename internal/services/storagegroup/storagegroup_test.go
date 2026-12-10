package storagegroup

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"rms/internal/domain/models"
	"rms/internal/services"
)

type stub struct {
	Storage
	saved models.StorageGroupInput
}

func (s *stub) AddStorageGroup(_ context.Context, in models.StorageGroupInput) (int64, error) {
	s.saved = in
	return 7, nil
}
func (s *stub) SetProductsStorageGroup(context.Context, []uuid.UUID, *int64, bool) error { return nil }
func (s *stub) StorageHierarchy(context.Context) ([]models.StorageHierarchyNode, error) {
	return nil, nil
}
func (s *stub) SetHierarchyStorageGroup(context.Context, []uuid.UUID, *int64) error { return nil }

func TestValidation(t *testing.T) {
	st := &stub{}
	s := New(st)
	ctx := context.Background()
	f := func(v float64) *float64 { return &v }
	for _, in := range []models.StorageGroupInput{
		{Name: " ", Icon: "bag"},
		{Name: "Икра", Icon: "unknown"},
		{Name: "Икра", Icon: "caviar", TempMin: f(-6)},
		{Name: "Икра", Icon: "caviar", TempMin: f(2), TempMax: f(1)},
		{Name: "Икра", Icon: "caviar", TempMin: f(-61), TempMax: f(0)},
		{Name: "Икра", Icon: "caviar", TempMin: f(-6.25), TempMax: f(0)},
	} {
		if _, err := s.AddStorageGroup(ctx, in); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%+v accepted: %v", in, err)
		}
	}
	got, err := s.AddStorageGroup(ctx, models.StorageGroupInput{Name: " Икра ", Note: " охлаждённая ", Icon: "caviar", TempMin: f(-6.5), TempMax: f(0)})
	if err != nil || got.ID != 7 || st.saved.Name != "Икра" || st.saved.Note != "охлаждённая" {
		t.Fatalf("%+v %+v %v", got, st.saved, err)
	}
	if _, err = s.AddStorageGroup(ctx, models.StorageGroupInput{Name: "Сухая полка", Icon: "bag"}); err != nil {
		t.Fatal(err)
	}

	zero := int64(0)
	one := int64(1)
	// A group and none at once is invalid.
	for _, in := range []models.StorageGroupAssignInput{{}, {Products: []uuid.UUID{uuid.Nil}}, {Products: []uuid.UUID{uuid.New()}, StorageGroupID: &zero}, {Products: []uuid.UUID{uuid.New()}, StorageGroupID: &one, None: true}} {
		if err = s.SetProductsStorageGroup(ctx, in); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%+v accepted: %v", in, err)
		}
	}
	if err = s.SetProductsStorageGroup(ctx, models.StorageGroupAssignInput{Products: []uuid.UUID{uuid.New()}}); err != nil {
		t.Fatal(err)
	}
	if err = s.SetProductsStorageGroup(ctx, models.StorageGroupAssignInput{Products: []uuid.UUID{uuid.New()}, None: true}); err != nil {
		t.Fatal(err)
	}
	for _, in := range []models.StorageHierarchyAssignInput{{}, {Nodes: []uuid.UUID{uuid.Nil}}, {Nodes: []uuid.UUID{uuid.New()}, StorageGroupID: &zero}} {
		if err = s.SetHierarchyStorageGroup(ctx, in); !errors.Is(err, services.ErrInvalid) {
			t.Fatalf("%+v accepted: %v", in, err)
		}
	}
	if err = s.SetHierarchyStorageGroup(ctx, models.StorageHierarchyAssignInput{Nodes: []uuid.UUID{uuid.New()}, StorageGroupID: &one}); err != nil {
		t.Fatal(err)
	}
}

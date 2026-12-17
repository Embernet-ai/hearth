package docs

import (
	"context"
	"errors"
	"testing"

	"github.com/Embernet-ai/hearth/internal/core"
)

type recordingStore struct {
	Store
	made []string
}

func (r *recordingStore) Create(_ context.Context, _ string, _ core.Subjects, p CreateParams) (*Document, error) {
	r.made = append(r.made, p.Kind)
	return &Document{Kind: p.Kind}, nil
}

func (r *recordingStore) CreateAsSystem(_ context.Context, _ string, _ RuleActor, p CreateParams, _ core.Ref) (*Document, error) {
	r.made = append(r.made, "system:"+p.Kind)
	return &Document{Kind: p.Kind}, nil
}

func TestNoPlantRefusesWhatMovedToEmberOps(t *testing.T) {
	rec := &recordingStore{}
	s := NoPlant(rec)
	for _, kind := range []string{KindWorkOrder, KindAsset, KindPurchaseOrder} {
		if _, err := s.Create(context.Background(), "o", nil, CreateParams{Kind: kind, Title: "x"}); !errors.Is(err, ErrPlantMoved) {
			t.Errorf("%s: want ErrPlantMoved, got %v", kind, err)
		}
	}
	// A rule with no kind named makes a work order, so it is refused as well.
	if _, err := s.CreateAsSystem(context.Background(), "o", RuleActor{PrincipalID: "p"}, CreateParams{}, core.Ref{ID: "x"}); !errors.Is(err, ErrPlantMoved) {
		t.Errorf("a rule's default kind: %v", err)
	}
	if err := s.CreateAsRule(context.Background(), "o", RuleActor{PrincipalID: "p"}, CreateParams{Kind: KindWorkOrder}, core.Ref{ID: "x"}); !errors.Is(err, ErrPlantMoved) {
		t.Errorf("as rule: %v", err)
	}
	if len(rec.made) != 0 {
		t.Fatalf("a plant record reached the store: %v", rec.made)
	}
	// Everything else passes through.
	for _, kind := range []string{KindTask, KindDoc, KindNote} {
		if _, err := s.Create(context.Background(), "o", nil, CreateParams{Kind: kind, Title: "x"}); err != nil {
			t.Errorf("%s refused: %v", kind, err)
		}
	}
	if len(rec.made) != 3 {
		t.Fatalf("made %v", rec.made)
	}
}

func (r *recordingStore) InstantiateKind(_ context.Context, _ string, p InstantiateParams) string {
	if p.Kind != "" {
		return p.Kind
	}
	return KindWorkOrder
}

func TestNoPlantRefusesATemplateThatMakesAWorkOrder(t *testing.T) {
	s := NoPlant(&recordingStore{})
	if _, err := s.Instantiate(context.Background(), "o", nil, InstantiateParams{TemplateID: "t"}); !errors.Is(err, ErrPlantMoved) {
		t.Errorf("a template with no kind: %v", err)
	}
	if _, err := s.InstantiateAsSystem(context.Background(), "o", RuleActor{PrincipalID: "p"}, InstantiateParams{TemplateID: "t", Kind: KindAsset}, core.Ref{ID: "x"}); !errors.Is(err, ErrPlantMoved) {
		t.Errorf("a system template: %v", err)
	}
}

func TestIsPlantKind(t *testing.T) {
	for kind, want := range map[string]bool{KindWorkOrder: true, KindAsset: true, KindPurchaseOrder: true, KindTask: false, KindDoc: false, KindWiki: false, KindDailyReport: false} {
		if IsPlantKind(kind) != want {
			t.Errorf("%s: %v", kind, !want)
		}
	}
}

package docs

import (
	"context"

	"github.com/Embernet-ai/hearth/internal/core"
)

// NoPlant is the docs store of an install with no EmberOps to make plant records in: it refuses a work order, an asset or a purchase
// order with ErrPlantMoved and passes everything else through. A work order made by a rule or a system write with no kind named is a
// work order, so it is refused too.
func NoPlant(s Store) Store { return noPlant{s} }

type noPlant struct{ Store }

func (n noPlant) Create(ctx context.Context, orgID string, actor core.Subjects, p CreateParams) (*Document, error) {
	if IsPlantKind(p.Kind) {
		return nil, ErrPlantMoved
	}
	return n.Store.Create(ctx, orgID, actor, p)
}

func (n noPlant) CreateAsAgent(ctx context.Context, orgID string, actor core.Subjects, p CreateParams) (*Document, error) {
	if IsPlantKind(p.Kind) {
		return nil, ErrPlantMoved
	}
	return n.Store.CreateAsAgent(ctx, orgID, actor, p)
}

func (n noPlant) CreateAsSystem(ctx context.Context, orgID string, actor RuleActor, p CreateParams, linkTo core.Ref) (*Document, error) {
	if p.Kind == "" || IsPlantKind(p.Kind) {
		return nil, ErrPlantMoved
	}
	return n.Store.CreateAsSystem(ctx, orgID, actor, p, linkTo)
}

func (n noPlant) CreateAsRule(ctx context.Context, orgID string, actor RuleActor, p CreateParams, linkTo core.Ref) error {
	_, err := n.CreateAsSystem(ctx, orgID, actor, p, linkTo)
	return err
}

func (n noPlant) Instantiate(ctx context.Context, orgID string, actor core.Subjects, p InstantiateParams) (*Document, error) {
	if IsPlantKind(n.Store.InstantiateKind(ctx, orgID, p)) {
		return nil, ErrPlantMoved
	}
	return n.Store.Instantiate(ctx, orgID, actor, p)
}

func (n noPlant) InstantiateAsSystem(ctx context.Context, orgID string, actor RuleActor, p InstantiateParams, linkTo core.Ref) (*Document, error) {
	if IsPlantKind(n.Store.InstantiateKind(ctx, orgID, p)) {
		return nil, ErrPlantMoved
	}
	return n.Store.InstantiateAsSystem(ctx, orgID, actor, p, linkTo)
}

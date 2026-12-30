package nmockapi

import (
	"context"
	"fmt"

	"github.com/ngrok/ngrok-api-go/v9"
)

// KubernetesOperatorsClient is a mock implementation of the ngrok API client for managing kubernetes operators.
type KubernetesOperatorsClient struct {
	baseClient[*ngrok.KubernetesOperator, ngrok.Paging]
}

func NewKubernetesOperatorsClient() *KubernetesOperatorsClient {
	return &KubernetesOperatorsClient{
		baseClient: newBase[*ngrok.KubernetesOperator, ngrok.Paging]("ko"),
	}
}

func (m *KubernetesOperatorsClient) Create(_ context.Context, item *ngrok.KubernetesOperatorCreate) (*ngrok.KubernetesOperator, error) {
	if m.createError != nil {
		return nil, m.createError
	}

	id := m.newID()
	newOp := &ngrok.KubernetesOperator{
		ID:          id,
		URI:         fmt.Sprintf("https://mock-api.ngrok.com/kubernetes_operators/%s", id),
		CreatedAt:   m.createdAt(),
		Description: item.Description,
		Metadata:    item.Metadata,
	}

	m.items[id] = newOp
	return newOp, nil
}

func (m *KubernetesOperatorsClient) Update(ctx context.Context, item *ngrok.KubernetesOperatorUpdate) (*ngrok.KubernetesOperator, error) {
	if m.updateError != nil {
		return nil, m.updateError
	}

	existingItem, err := m.Get(ctx, item.ID)
	if err != nil {
		return nil, err
	}

	// Update is not used much in tests, just keep it simple
	if item.Description != nil {
		existingItem.Description = *item.Description
	}
	if item.Metadata != nil {
		existingItem.Metadata = *item.Metadata
	}

	m.items[item.ID] = existingItem
	return existingItem, nil
}

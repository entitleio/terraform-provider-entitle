package client

import "github.com/google/uuid"

func (w WorkflowIndexResultResponseSchema) GetID() uuid.UUID {
	return w.Id
}
func (w WorkflowIndexResultResponseSchema) GetName() string {
	return w.Name
}

func (b BundleIndexResultResponseSchema) GetID() uuid.UUID {
	return b.Id
}
func (b BundleIndexResultResponseSchema) GetName() string {
	return b.Name
}

func (i IntegrationBaseResponseSchema) GetID() uuid.UUID {
	return i.Id
}
func (i IntegrationBaseResponseSchema) GetName() string {
	return i.Name
}

func (i IntegrationResourceRoleListItemResponseSchema) GetID() uuid.UUID {
	return i.Id
}
func (i IntegrationResourceRoleListItemResponseSchema) GetName() string {
	return i.Name
}
func (i IntegrationResourceRoleListItemResponseSchema) GetExternalID() string {
	v, err := i.ExternalId.Get()
	if err != nil {
		return ""
	}

	return v
}

func (i IntegrationResourceListItemResponseSchema) GetID() uuid.UUID {
	return i.Id
}
func (i IntegrationResourceListItemResponseSchema) GetName() string {
	return i.Name
}
func (i IntegrationResourceListItemResponseSchema) GetExternalID() string {
	v, err := i.ExternalId.Get()
	if err != nil {
		return ""
	}

	return v
}

func (i IntegrationResourceRoleListResultSchema) GetID() uuid.UUID {
	return i.Id
}
func (i IntegrationResourceRoleListResultSchema) GetName() string {
	return i.Name
}
func (i IntegrationResourceRoleListResultSchema) GetExternalID() string {
	v, err := i.ExternalId.Get()
	if err != nil {
		return ""
	}

	return v
}

func (i IntegrationResourceDetailedListItemResponseSchema) GetID() uuid.UUID {
	return i.Id
}
func (i IntegrationResourceDetailedListItemResponseSchema) GetName() string {
	return i.Name
}
func (i IntegrationResourceDetailedListItemResponseSchema) GetExternalID() string {
	return i.ExternalId
}

func (i IntegrationListItemResponseSchema) GetID() uuid.UUID {
	return i.Id
}
func (i IntegrationListItemResponseSchema) GetName() string {
	return i.Name
}

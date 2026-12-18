package config

import "fmt"

// Provider configures one provider id in models.json. Key and header values
// starting with "$" name an environment variable.
type Provider struct {
	Name    string            `json:"name"`
	BaseURL string            `json:"baseUrl"`
	WireAPI string            `json:"wireApi"`
	Key     string            `json:"key,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Models  map[string]Model  `json:"models"`
}

func (p *Provider) validate(id string) error {
	if id == "" {
		return fmt.Errorf("%w: empty provider id", ErrInvalidModels)
	}
	if err := validateValue(p.Key); err != nil {
		return fmt.Errorf("%w: provider %s key", err, id)
	}
	for name, value := range p.Headers {
		if err := validateValue(value); err != nil {
			return fmt.Errorf("%w: provider %s header %s", err, id, name)
		}
	}
	for modelID, model := range p.Models {
		if modelID == "" {
			return fmt.Errorf("%w: provider %s has empty model id", ErrInvalidModels, id)
		}
		if err := model.validate(); err != nil {
			return fmt.Errorf("%w: provider %s model %s", err, id, modelID)
		}
	}
	return nil
}

func validateValue(value string) error {
	if value == "$" {
		return fmt.Errorf("%w: missing env name after $", ErrInvalidModels)
	}
	return nil
}

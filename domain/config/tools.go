package config

import "encoding/json"

// ToolDefinition decrit une fonction que le modele peut appeler, au format
// OpenAI (`{"type":"function","function":{...}}`).
//
// Ces types ne sont jamais persistes : une requete les fournit, RequestOptions
// les depose sur la copie effective de la configuration, et le provider les
// transmet tels quels. Ils vivent dans ce paquet parce que ChatConfig est
// l'unique representation en circulation entre le cas d'usage et le provider.
type ToolDefinition struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction porte le nom, la description et le JSON Schema des parametres
// d'un outil. Parameters reste du JSON brut : le bridge ne l'interprete pas, il
// doit atteindre le provider sans reecriture.
type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Strict      *bool           `json:"strict,omitempty"`
}

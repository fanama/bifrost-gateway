package chat

import (
	"encoding/json"
	"strings"

	"bridge-gateway/domain/config"
	"bridge-gateway/domain/errs"
)

// ChatMessage est un tour de conversation au format OpenAI.
//
// ToolCalls porte les appels demandes par l'assistant et ToolCallID relie un
// message de role "tool" a l'appel qu'il alimente : sans eux, une conversation
// d'agent perdrait le lien entre un outil et son resultat.
type ChatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

// ToolCall est un appel d'outil demande par le modele.
type ToolCall struct {
	ID       string           `json:"id,omitempty"`
	Type     string           `json:"type,omitempty"`
	Function ToolCallFunction `json:"function"`
}

// ToolCallFunction porte le nom de l'outil et ses arguments, deja serialises
// par le modele : ils ne sont pas reinterpretes par le bridge.
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolCallDelta est un fragment d'appel d'outil recu dans un flux.
//
// Les providers emettent le nom dans le premier fragment puis les arguments par
// morceaux : chaque fragment garde donc son Index pour que le client puisse les
// recomposer sans les confondre avec un appel voisin.
type ToolCallDelta struct {
	Index     int    `json:"index"`
	ID        string `json:"id,omitempty"`
	Type      string `json:"type,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// ToolCallDeltaFrom deplie des appels complets en fragments d'un seul morceau :
// le repli non streame d'un provider doit produire la meme forme qu'un flux.
func ToolCallDeltaFrom(calls []ToolCall) []ToolCallDelta {
	if len(calls) == 0 {
		return nil
	}
	out := make([]ToolCallDelta, 0, len(calls))
	for i, call := range calls {
		out = append(out, ToolCallDelta{
			Index:     i,
			ID:        call.ID,
			Type:      call.Type,
			Name:      call.Function.Name,
			Arguments: call.Function.Arguments,
		})
	}
	return out
}

type ChatRequest struct {
	Model             string                  `json:"model"`
	Messages          []ChatMessage           `json:"messages"`
	Tools             []config.ToolDefinition `json:"tools,omitempty"`
	ToolChoice        json.RawMessage         `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool                   `json:"parallel_tool_calls,omitempty"`
	Metadata          *RequestMetadata        `json:"metadata,omitempty"`
	BifrostMetadata   *RequestMetadata        `json:"bifrost_metadata,omitempty"`
	ResponseFormat    map[string]any          `json:"response_format,omitempty"`
	Labels            map[string]string       `json:"labels,omitempty"`
	Temperature       *float64                `json:"temperature,omitempty"`
	TopP              *float64                `json:"top_p,omitempty"`
	MaxTokens         *int                    `json:"max_tokens,omitempty"`
	FrequencyPenalty  *float64                `json:"frequency_penalty,omitempty"`
	PresencePenalty   *float64                `json:"presence_penalty,omitempty"`
	Stream            bool                    `json:"stream,omitempty"`
	StreamOptions     *StreamOptions          `json:"stream_options,omitempty"`
	// MaxCompletionTokens est le successeur de max_tokens. Il n'est lu que
	// lorsqu'il est present, pour ne pas ecraser un max_tokens du client.
	MaxCompletionTokens *int `json:"max_completion_tokens,omitempty"`
	// ReasoningEffort active, desactive ("none") ou dose le thinking. Absent,
	// la configuration active garde la main.
	ReasoningEffort *string `json:"reasoning_effort,omitempty"`
}

// StreamOptions regle le comportement du flux SSE, comme chez OpenAI.
// IncludeUsage demande une trame finale de consommation, distincte des autres.
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage,omitempty"`
}

type EnrichedRequest struct {
	Model          string
	Messages       []ChatMessage
	ResponseFormat map[string]any
	Labels         map[string]string
	Temperature    *float64
	MaxTokens      *int
	Stream         bool
}

func ExtractMetadata(req *ChatRequest) *RequestMetadata {
	if req.Metadata != nil {
		return req.Metadata
	}
	if req.BifrostMetadata != nil {
		return req.BifrostMetadata
	}
	return nil
}

// RequestOptions regroupe les reglages qu'un appelant peut surcharger pour un
// appel. Ils l'emportent sur la configuration active, comme chez OpenAI, ou la
// requete prime toujours sur la configuration.
//
// Chaque champ est un pointeur pour distinguer "absent" de "explicitement mis a
// zero" : sans cela, une requete ne pourrait pas forcer temperature a 0.
type RequestOptions struct {
	Temperature         *float64
	TopP                *float64
	MaxTokens           *int
	FrequencyPenalty    *float64
	PresencePenalty     *float64
	ResponseFormat      map[string]any
	MaxCompletionTokens *int
	ReasoningEffort     *string
	Tools               []config.ToolDefinition
	ToolChoice          json.RawMessage
	ParallelToolCalls   *bool
}

// OptionsFrom isole les reglages surchargeables d'une requete complete.
func OptionsFrom(req *ChatRequest) *RequestOptions {
	if req == nil {
		return nil
	}
	return &RequestOptions{
		Temperature:         req.Temperature,
		TopP:                req.TopP,
		MaxTokens:           req.MaxTokens,
		FrequencyPenalty:    req.FrequencyPenalty,
		PresencePenalty:     req.PresencePenalty,
		ResponseFormat:      req.ResponseFormat,
		MaxCompletionTokens: req.MaxCompletionTokens,
		ReasoningEffort:     req.ReasoningEffort,
		Tools:               req.Tools,
		ToolChoice:          req.ToolChoice,
		ParallelToolCalls:   req.ParallelToolCalls,
	}
}

// Apply rend une copie de la configuration sur laquelle les reglages de la
// requete ont ete appliques.
//
// La surcharge passe par une copie plutot que par une nouvelle forme transportee
// jusqu'au provider : la configuration reste l'unique representation en
// circulation, donc cache, routeur et client Bifrost n'ont pas a savoir qu'une
// requete a surcharge quelque chose. Le modele, lui, n'est jamais surcharge : il
// reste celui de la configuration active.
func (o *RequestOptions) Apply(cfg *config.ChatConfig) (*config.ChatConfig, error) {
	out := *cfg
	if o == nil {
		return &out, nil
	}

	if err := o.applySampling(&out); err != nil {
		return nil, err
	}
	o.applyTools(&out)
	if o.ResponseFormat != nil {
		format, schema, err := config.ParseResponseFormat(o.ResponseFormat)
		if err != nil {
			return nil, &errs.InvalidRequestError{Param: "response_format", Reason: err.Error()}
		}
		out.ResponseFormat = format
		out.ResponseSchema = schema
	}

	return &out, nil
}

// applyTools depose les outils de l'appel sur la copie effective. Ils suivent
// la meme route que les autres surcharges : la configuration persistee n'en
// garde aucune trace.
func (o *RequestOptions) applyTools(out *config.ChatConfig) {
	out.Tools = o.Tools
	out.ToolChoice = o.ToolChoice
	out.ParallelToolCalls = o.ParallelToolCalls
}

func (o *RequestOptions) applySampling(out *config.ChatConfig) error {
	if o.Temperature != nil {
		out.Temperature = o.Temperature
	}
	if o.TopP != nil {
		out.TopP = o.TopP
	}
	if o.MaxTokens != nil {
		out.MaxTokens = o.MaxTokens
	}
	// max_completion_tokens est le successeur de max_tokens : les modeles de
	// raisonnement refusent l'ancien, ils n'acceptent que le nouveau.
	if o.MaxCompletionTokens != nil {
		out.MaxTokens = o.MaxCompletionTokens
	}
	if o.FrequencyPenalty != nil {
		out.FrequencyPenalty = o.FrequencyPenalty
	}
	if o.PresencePenalty != nil {
		out.PresencePenalty = o.PresencePenalty
	}
	return o.applyReasoning(out)
}

func (o *RequestOptions) applyReasoning(out *config.ChatConfig) error {
	if o.ReasoningEffort == nil {
		return nil
	}
	effort := strings.ToLower(strings.TrimSpace(*o.ReasoningEffort))
	if !config.ValidReasoningEffort(effort) {
		return &errs.InvalidRequestError{Param: "reasoning_effort", Reason: "doit valoir none, minimal, low, medium, high ou etre vide"}
	}
	// Desactiver le thinking reste toujours accepte : sur un provider qui ne
	// raisonne pas, c'est simplement sans effet. Activer un niveau, non.
	if effort != "" && effort != "none" && !config.ProviderSupportsReasoning(out.Provider) {
		return &errs.InvalidRequestError{Param: "reasoning_effort", Reason: "non pris en charge par le provider " + out.Provider}
	}
	out.ReasoningEffort = effort
	return nil
}

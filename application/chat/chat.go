package chat

import (
	"context"
	"strings"

	"bridge-gateway/domain"
)

type ChatUseCase struct {
	configs domain.ChatConfigRepository
	enrich  *domain.EnrichmentService
	llm     domain.LLMProvider
}

func NewChatUseCase(
	configs domain.ChatConfigRepository,
	enrich *domain.EnrichmentService,
	llm domain.LLMProvider,
) *ChatUseCase {
	return &ChatUseCase{configs: configs, enrich: enrich, llm: llm}
}

const maxHistory = 40

// ChatResult porte l'historique complete de la conversation et le modele qui a
// reellement produit la reponse.
//
// Model est distinct du modele de la configuration demandee : le routeur peut
// avoir substitue un autre tier, et l'appelant doit pouvoir l'annoncer.
type ChatResult struct {
	Messages []domain.ChatMessage
	// Model est le modele qui a reellement repondu, RequestedModel celui de la
	// configuration demandee. Ils different des que le routeur substitue un tier.
	Model          string
	RequestedModel string
	// ReasoningEffort est le niveau transmis au provider pour cet appel : celui
	// de la configuration, sauf surcharge de la requete. Vide signifie que le
	// provider a applique son defaut.
	ReasoningEffort string
	// ToolCalls reprend les outils demandes par le modele pour ce tour. Un tour
	// qui en porte n'a pas de texte : le client les execute puis rappelle.
	ToolCalls []domain.ToolCall
	// FinishReason reprend l'arret annonce par le provider (stop, length,
	// tool_calls). Vide quand le provider n'en annonce aucun.
	FinishReason string
}

// Send envoie un tour utilisateur ajoute a un historique.
//
// C'est l'interface des clients qui ne construisent qu'un message a la fois
// (l'UI web). Une conversation d'agent, elle, arrive deja construite avec ses
// appels d'outil et leurs resultats : elle passe par SendMessages.
func (u *ChatUseCase) Send(
	ctx context.Context,
	cfgID string,
	history []domain.ChatMessage,
	message string,
	opts *domain.RequestOptions,
) (ChatResult, error) {
	messages, err := conversation(history, message)
	if err != nil {
		return ChatResult{}, err
	}
	return u.SendMessages(ctx, cfgID, messages, opts)
}

// SendMessages envoie une conversation deja construite, roles et appels
// d'outil compris.
func (u *ChatUseCase) SendMessages(
	ctx context.Context,
	cfgID string,
	messages []domain.ChatMessage,
	opts *domain.RequestOptions,
) (ChatResult, error) {
	cfg, prepared, enriched, err := u.prepare(ctx, cfgID, messages, opts)
	if err != nil {
		return ChatResult{}, err
	}

	reply, err := u.llm.Chat(ctx, cfg, enriched)
	if err != nil {
		return ChatResult{}, err
	}

	return ChatResult{
		Messages:        withAssistant(prepared, reply),
		Model:           reply.Model,
		RequestedModel:  cfg.Model,
		ReasoningEffort: cfg.EffectiveReasoningEffort(),
		ToolCalls:       reply.ToolCalls,
		FinishReason:    reply.FinishReason,
	}, nil
}

// Stream rend la meme reponse que Send mais fragment par fragment.
//
// Le modele reellement utilise est porte par les fragments eux-memes, car il
// n'est connu qu'une fois le premier recus : il peut differer de cfg.Model si le
// routeur a substitue un tier.
func (u *ChatUseCase) Stream(
	ctx context.Context,
	cfgID string,
	history []domain.ChatMessage,
	message string,
	opts *domain.RequestOptions,
) (<-chan domain.StreamEvent, error) {
	messages, err := conversation(history, message)
	if err != nil {
		return nil, err
	}
	return u.StreamMessages(ctx, cfgID, messages, opts)
}

// StreamMessages streame une conversation deja construite, y compris les
// appels d'outil : le client peut ainsi executer un outil des la fin du flux.
func (u *ChatUseCase) StreamMessages(
	ctx context.Context,
	cfgID string,
	messages []domain.ChatMessage,
	opts *domain.RequestOptions,
) (<-chan domain.StreamEvent, error) {
	cfg, _, enriched, err := u.prepare(ctx, cfgID, messages, opts)
	if err != nil {
		return nil, err
	}

	return domain.StreamFrom(ctx, u.llm, cfg, enriched)
}

// prepare factorise la partie commune a l'envoi et au flux : resolution de la
// configuration, fenetre d'historique et enrichissement. Les deux chemins
// doivent envoyer exactement la meme conversation au provider, sinon un meme
// prompt repondrait differemment selon le mode.
func (u *ChatUseCase) prepare(
	ctx context.Context,
	cfgID string,
	messages []domain.ChatMessage,
	opts *domain.RequestOptions,
) (*domain.ChatConfig, []domain.ChatMessage, []domain.ChatMessage, error) {
	stored, err := u.configs.Get(ctx, cfgID)
	if err != nil {
		return nil, nil, nil, err
	}

	// Overrides apply to a copy: the stored configuration is never mutated by
	// a call, and the provider still sees a single ChatConfig.
	cfg, err := opts.Apply(stored)
	if err != nil {
		return nil, nil, nil, err
	}

	if len(messages) == 0 {
		return nil, nil, nil, &domain.ValidationError{Fields: []string{"messages"}}
	}

	windowed := window(messages)
	enriched, err := u.enrich.Enrich(enrichmentRequest(cfg, windowed))
	if err != nil {
		return nil, nil, nil, err
	}
	return cfg, windowed, enriched.Messages, nil
}

// conversation valide le message puis l'ajoute a l'historique.
func conversation(history []domain.ChatMessage, message string) ([]domain.ChatMessage, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return nil, &domain.ValidationError{Fields: []string{"message"}}
	}

	windowed := window(history)
	messages := make([]domain.ChatMessage, len(windowed), len(windowed)+1)
	copy(messages, windowed)
	return append(messages, domain.ChatMessage{Role: "user", Content: message}), nil
}

// window keeps the most recent history entries. It never starts on an orphan
// tool result: without the assistant call that produced it, the provider would
// reject the conversation.
func window(messages []domain.ChatMessage) []domain.ChatMessage {
	if len(messages) > maxHistory {
		messages = messages[len(messages)-maxHistory:]
	}
	for len(messages) > 1 && messages[0].Role == "tool" {
		messages = messages[1:]
	}
	return messages
}

// withAssistant rend l'historique complete en y ajoutant la reponse, appels
// d'outil compris, sans ecrire dans la tranche de l'appelant.
func withAssistant(messages []domain.ChatMessage, reply domain.LLMResult) []domain.ChatMessage {
	out := make([]domain.ChatMessage, len(messages), len(messages)+1)
	copy(out, messages)
	return append(out, domain.ChatMessage{
		Role:      "assistant",
		Content:   reply.Content,
		ToolCalls: reply.ToolCalls,
	})
}

// enrichmentRequest mirrors the resolved configuration into the payload the
// enrichment service consumes.
func enrichmentRequest(cfg *domain.ChatConfig, messages []domain.ChatMessage) *domain.ChatRequest {
	return &domain.ChatRequest{
		Model:    cfg.Model,
		Messages: messages,
		Metadata: &domain.RequestMetadata{
			TeamMetadata: &domain.TeamMetadata{
				SystemPrompt: cfg.SystemPrompt,
				DefaultModel: cfg.Model,
			},
		},
		Temperature:    cfg.Temperature,
		MaxTokens:      cfg.MaxTokens,
		ResponseFormat: cfg.ResponseFormatMap(),
	}
}

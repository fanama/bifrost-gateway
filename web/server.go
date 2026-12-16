package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"

	"bridge-gateway/domain"
)

//go:embed templates/*.html
//go:embed static/*
var files embed.FS

// uiShared regroupe ce que tous les sous-contrôleurs partagent : le rendu des
// templates et les listes (providers, modeles) utilisées par les formulaires.
// Chaque contrôleur par domaine l'embarque et ne détient en plus que ses
// propres ports : c'est le découpage en responsabilités (SRP) de la couche
// delivery, sans dupliquer le rendu.
type uiShared struct {
	templates  *template.Template
	providers  providerService
	models     modelService
	ollamaBase string
}

// Server est la façade du serveur UI HTMX : elle assemble les sous-contrôleurs
// par domaine et publie le routing. Elle ne dépend que des ports déclarés dans
// ports.go (interfaces de consommateur), pas des types concrets des cas
// d'usage : c'est l'inversion de dépendance au niveau de la couche delivery.
type Server struct {
	chat       chatController
	embeddings embeddingsController
	providers  providersController
	models     modelsController
	projects   projectsController
	monitoring monitoringController
	rag        ragController
}

func NewServer(
	chat chatService,
	configs configService,
	models modelService,
	projects projectService,
	keys keyService,
	providers providerService,
	catalog catalogService,
	embeddings embeddingService,
	metrics metricsService,
	ollamaBase string,
	ragServices ...ragService,
) (*Server, error) {
	tmpl, err := template.New("").Funcs(templateFuncs()).ParseFS(files, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	shared := uiShared{templates: tmpl, providers: providers, models: models, ollamaBase: ollamaBase}
	rag := ragController{uiShared: shared, projects: projects, configs: configs}
	if len(ragServices) > 0 && ragServices[0] != nil {
		rag.rag = ragServices[0]
	}
	chatUI := chatController{uiShared: shared, chat: chat, configs: configs, rag: rag.rag}
	return &Server{
		chat:       chatUI,
		embeddings: embeddingsController{uiShared: shared, embeddings: embeddings},
		providers:  providersController{uiShared: shared},
		models:     modelsController{uiShared: shared, catalog: catalog},
		projects:   projectsController{uiShared: shared, projects: projects, configs: configs, keys: keys},
		monitoring: monitoringController{uiShared: shared, metrics: metrics},
		rag:        rag,
	}, nil
}

// templateFuncs exposes the formatting helpers used by the templates.
func templateFuncs() template.FuncMap {
	return template.FuncMap{
		"f": func(p *float64) string {
			if p == nil {
				return ""
			}
			return strconv.FormatFloat(*p, 'f', -1, 64)
		},
		"i": func(p *int) string {
			if p == nil {
				return ""
			}
			return strconv.Itoa(*p)
		},
		"short":          shortText,
		"head":           headLabel,
		"dur":            formatDuration,
		"ago":            formatAgo,
		"barh":           barHeight,
		"md":             renderMarkdown,
		"chunkingLabel":  domain.RAGChunkingLabel,
		"retrievalLabel": domain.RAGRetrievalLabel,
		"rerankLabel":    domain.RAGRerankLabel,
		"reasoningLabel": reasoningLabel,
	}
}

// reasoningLabel translates a reasoning effort value for the chat page.
func reasoningLabel(effort string) string {
	switch effort {
	case "none":
		return "désactivé"
	case "minimal":
		return "minimal"
	case "low":
		return "faible"
	case "medium":
		return "moyen"
	case "high":
		return "élevé"
	default:
		return effort
	}
}

// shortText truncates a label to max runes with an ellipsis, for the diagram
// boxes where a long model name would overflow.
func shortText(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max-1]) + "…"
}

// headLabel keeps the short part of a label like "MMR (diversité)" -> "MMR".
func headLabel(label string) string {
	if i := strings.Index(label, " ("); i > 0 {
		return label[:i]
	}
	return label
}

// Register publie le routing de l'UI : chaque route est deleguee au
// sous-contrôleur du domaine concerne.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.chat.pageChat)
	mux.HandleFunc("POST /chat/send", s.chat.chatSend)
	mux.HandleFunc("GET /chat/configs/{cid}/edit", s.chat.editChatConfigForm)
	mux.HandleFunc("POST /chat/configs/{cid}", s.chat.updateChatConfig)

	mux.HandleFunc("GET /embeddings-test", s.embeddings.pageEmbeddings)
	mux.HandleFunc("POST /embeddings-test/compute", s.embeddings.computeEmbeddings)

	s.registerMonitoring(mux)

	mux.HandleFunc("GET /models", s.models.pageModels)
	mux.HandleFunc("POST /models", s.models.createModel)
	mux.HandleFunc("DELETE /models/{id}", s.models.deleteModel)

	mux.HandleFunc("GET /providers", s.providers.pageProviders)
	mux.HandleFunc("POST /providers", s.providers.createProvider)
	mux.HandleFunc("GET /providers/{id}/edit", s.providers.editProviderForm)
	mux.HandleFunc("POST /providers/{id}", s.providers.updateProvider)
	mux.HandleFunc("DELETE /providers/{id}", s.providers.deleteProvider)

	mux.HandleFunc("GET /projects", s.projects.pageProjects)
	mux.HandleFunc("POST /projects", s.projects.createProject)
	mux.HandleFunc("GET /projects/{pid}", s.projects.pageProjectDetail)
	mux.HandleFunc("POST /projects/{pid}/configs", s.projects.createProjectConfig)
	mux.HandleFunc("GET /projects/{pid}/configs/models", s.projects.projectConfigModels)
	mux.HandleFunc("GET /projects/{pid}/configs/fallback-row", s.projects.newFallbackRow)
	mux.HandleFunc("GET /projects/{pid}/configs/{cid}/edit", s.projects.editProjectConfigForm)
	mux.HandleFunc("POST /projects/{pid}/configs/{cid}", s.projects.updateProjectConfig)
	mux.HandleFunc("POST /projects/{pid}/configs/{cid}/activate", s.projects.activateProjectConfig)
	mux.HandleFunc("POST /projects/{pid}/configs/{cid}/duplicate", s.projects.duplicateProjectConfig)
	mux.HandleFunc("DELETE /projects/{pid}/configs/{cid}", s.projects.deleteProjectConfig)
	mux.HandleFunc("POST /projects/{pid}/keys", s.projects.createProjectKey)
	mux.HandleFunc("DELETE /projects/{pid}/keys/{kid}", s.projects.deleteProjectKey)
	s.rag.register(mux)
	mux.HandleFunc("GET /configs", s.redirectToProjects)

	mux.Handle("GET /static/", http.FileServer(http.FS(files)))
}

// registerMonitoring publie le tableau de bord, son fragment auto-rafraichi,
// ses snapshots et le journal des appels LLM. Le groupe est sorti de Register
// pour garder la table de routing lisible.
func (s *Server) registerMonitoring(mux *http.ServeMux) {
	mux.HandleFunc("GET /monitoring", s.monitoring.pageMonitoring)
	mux.HandleFunc("GET /monitoring/stats", s.monitoring.stats)
	mux.HandleFunc("GET /monitoring/events", s.monitoring.events)
	mux.HandleFunc("GET /monitoring/metrics.json", s.monitoring.metricsJSON)
	mux.HandleFunc("GET /monitoring/logs", s.monitoring.logsModal)
	mux.HandleFunc("GET /monitoring/logs.json", s.monitoring.logsJSON)
	mux.HandleFunc("GET /monitoring/logs.csv", s.monitoring.logsCSV)
}

func (s *Server) redirectToProjects(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/projects", http.StatusSeeOther)
}

// ---- Helpers partages (uiShared) ----

func (s *uiShared) render(w http.ResponseWriter, name string, data any) {
	if err := s.templates.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("template %s error: %v", name, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func (s *uiShared) renderToast(w http.ResponseWriter, retarget, message string) {
	w.Header().Set("HX-Retarget", retarget)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	s.render(w, "toast_error", message)
}

// ---- Helpers UI ----

func (s *uiShared) providerList(ctx context.Context) []domain.Provider {
	list, err := s.providers.List(ctx)
	if err != nil {
		return nil
	}
	return list
}

func (s *uiShared) providerNames(ctx context.Context) []string {
	list := s.providerList(ctx)
	names := make([]string, 0, len(list))
	for _, p := range list {
		names = append(names, p.Name)
	}
	return names
}

func (s *uiShared) baseForm(ctx context.Context, pid string, editing *domain.ChatConfig) configFormData {
	providers := s.providerList(ctx)
	data := configFormData{
		ProjectID:   pid,
		Action:      "/projects/" + pid + "/configs",
		Editing:     editing,
		IsCreate:    editing == nil,
		UseDefaults: editing == nil,
		Providers:   providers,
		SelectID:    "cfg-model",
		ModelField:  "model",
		Required:    true,
	}
	if editing != nil {
		data.Action += "/" + editing.ID
		data.SelectedProvider = editing.Provider
		data.SelectedModel = editing.Model
		data.Fallbacks = s.fallbackRows(ctx, pid, editing.FallbackModels)
	}
	data.Models = hintWithModel(s.modelHints(ctx, data.SelectedProvider), data.SelectedModel)
	data.SchemaFieldTypes = domain.SchemaFieldTypes()
	data.SchemaFields = schemaRowsFromStored(editingSchema(editing))
	data.ResponseSchema = ""
	if editing != nil {
		data.ResponseSchema = editing.ResponseSchema
		data.EditingFormat = editing.EffectiveResponseFormat()
	}
	return data
}

func (s *uiShared) modelHints(ctx context.Context, provider string) []string {
	models, err := s.models.ListForProvider(ctx, provider)
	if err != nil {
		return nil
	}
	hints := make([]string, 0, len(models))
	for _, m := range models {
		hints = append(hints, m.Name)
	}
	return hints
}

func IsNotFound(err error) bool {
	return errors.Is(err, domain.ErrConfigNotFound)
}

var _ = IsNotFound

package rag

import (
	"regexp"
	"strings"
)

const (
	graphMaxLabel       = 120
	graphMaxDescription = 200
	graphMaxMentions    = 32
	graphMaxGap         = 8
	graphMaxRelations   = 60
	coOccurrence        = "co_occurs_with"
)

var (
	graphTokens    = regexp.MustCompile(`[\p{L}\p{N}_]+(?:-+[\p{L}\p{N}_]+)*`)
	acronymPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)
)

var (
	graphStopwords = wordSet(`
    a an the this that these those it he she they we you i his her its their our my
    your and but or so if when while because however therefore thus then there here
    in on at by for with without from to of as also not no yes all some any each
    every other another more most less least such same both either neither
    ce cette ces cet son sa ses leur leurs il elle ils elles on nous vous je tu qui
    que quoi dont mais or donc car si comme ainsi alors ensuite puis enfin
    cependant toutefois néanmoins pourtant dans sur sous avec sans pour par chez
    entre vers depuis pendant avant après selon malgré lorsque quand aussi encore
    toujours jamais très plus moins tout tous toutes chaque plusieurs certains
    certaines autre autres même mêmes figure tableau table chapitre chapter section
    annexe appendix annex exemple example note source page article`)
	graphConnectors = wordSet(`de du des d la le les l of the von van del da`)
	graphParticles  = wordSet(`a au aux avec chez d dans de des du en entre pour sous sur vers`)
	graphOrgWords   = wordSet(`
    sa sas sarl eurl sci snc gmbh inc ltd llc plc ag nv bv corp group groupe
    holding bank banque compagnie company assurances insurance fondation foundation`)
	graphVerbStems = map[string]string{
		"accompagn": "accompagne", "achet": "achete", "collabor": "collabore",
		"conseill": "conseille", "cre": "cree", "dirig": "dirige", "edit": "edite",
		"employ": "emploie", "financ": "finance", "fond": "fonde", "ger": "gere",
		"integr": "integre", "nomm": "nomme", "particip": "participe",
		"possed": "possede", "presid": "preside", "produit": "produit",
		"publi": "publie", "rachet": "rachete", "recrut": "recrute", "redig": "redige",
		"remplac": "remplace", "represent": "represente", "sieg": "siege",
		"sign": "signe", "travaill": "travaille", "utilis": "utilise",
	}
	graphVerbEndings = []string{
		"e", "es", "ent", "ons", "ez", "ais", "ait", "ions", "iez", "aient",
		"er", "ee", "ees", "ant", "era", "erait", "eront",
	}
	graphIrregularVerbs = map[string]string{
		"appartient": "appartient", "appartiennent": "appartient",
		"appartenait": "appartient", "detient": "detient", "detiennent": "detient",
		"detenait": "detient", "detenu": "detient", "detenus": "detient",
		"emploie": "emploie", "emploient": "emploie", "produisent": "produit",
		"produisait": "produit", "rejoint": "rejoint", "rejoignent": "rejoint",
	}
	graphVerbForms = buildVerbForms()
)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

func buildVerbForms() map[string]string {
	forms := map[string]string{}
	for stem, predicate := range graphVerbStems {
		for _, ending := range graphVerbEndings {
			forms[stem+ending] = predicate
		}
	}
	for form, predicate := range graphIrregularVerbs {
		forms[form] = predicate
	}
	return forms
}

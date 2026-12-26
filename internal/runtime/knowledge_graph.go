package runtime

import (
	"net/http"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/features/knowledgegraph"
)

type (
	kgNode = knowledgegraph.Node
	kgEdge = knowledgegraph.Edge
)

var (
	kgUUIDStemRe = knowledgegraph.UUIDStemRe
	kgCfgOnce    sync.Once
)

func ensureKnowledgeGraphConfigured() {
	ensureMemoryConfigured()
	kgCfgOnce.Do(func() {
		knowledgegraph.Configure(runtimeHost)
	})
}

func apiKnowledgeGraph(w http.ResponseWriter, r *http.Request) {
	ensureKnowledgeGraphConfigured()
	knowledgegraph.HandleGraph(w, r)
}
func apiKnowledgeNodeDetail(w http.ResponseWriter, r *http.Request) {
	ensureKnowledgeGraphConfigured()
	knowledgegraph.HandleNodeDetail(w, r)
}
func apiKnowledgeVaults(w http.ResponseWriter, r *http.Request) {
	ensureKnowledgeGraphConfigured()
	knowledgegraph.HandleVaults(w, r)
}
func apiKnowledgeRelation(w http.ResponseWriter, r *http.Request) {
	ensureKnowledgeGraphConfigured()
	knowledgegraph.HandleRelation(w, r)
}
func apiKnowledgeOpen(w http.ResponseWriter, r *http.Request) {
	ensureKnowledgeGraphConfigured()
	knowledgegraph.HandleOpen(w, r)
}

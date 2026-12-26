package runtime

import (
	"net/http"

	"github.com/margetrp-hub/tomodesk/internal/features/codexpets"
)

type codexPetItemDTO = codexpets.PetDTO

func newCodexPetsService() *codexpets.Service {
	return codexpets.NewService(codexpets.Deps{
		CodexHomeDir: codexHomeDir,
		HomeDir:      homeDir,
		UserAgent:    func() string { return appName + "/" + version },
		OpenFolder:   openFolderInFileManager,
	})
}

func apiCodexPetsList(w http.ResponseWriter, r *http.Request) {
	newCodexPetsService().HandleList(w, r)
}

func apiCodexPetsSprite(w http.ResponseWriter, r *http.Request) {
	newCodexPetsService().HandleSprite(w, r)
}

func apiCodexPetsImport(w http.ResponseWriter, r *http.Request) {
	newCodexPetsService().HandleImport(w, r)
}

func apiCodexPetsDelete(w http.ResponseWriter, r *http.Request) {
	newCodexPetsService().HandleDelete(w, r)
}

func apiCodexPetsOpenDir(w http.ResponseWriter, r *http.Request) {
	newCodexPetsService().HandleOpenDir(w, r)
}

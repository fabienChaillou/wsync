package workflows

// TaskQueue partagée entre le server (qui démarre) et le worker (qui exécute).
const TaskQueue = "demo-queue"

// Steps : ordre et suffixes des workflows enfants.
var Steps = []string{"a", "b", "c"}

// ChildID dérive l'ID d'un enfant depuis l'ID du parent.
// Utilisé par le worker (pour nommer les enfants) et par le server
// (pour renvoyer / consulter les IDs).
func ChildID(parentID, step string) string {
	return parentID + "-" + step
}

type InputA struct {
	Name string `json:"name"`
}

type InputB struct {
	Count int `json:"count"`
}

type InputC struct {
	Enabled bool     `json:"enabled"`
	Tags    []string `json:"tags"`
}

type OrchestratorInput struct {
	A InputA `json:"a"`
	B InputB `json:"b"`
	C InputC `json:"c"`
}

type OrchestratorResult struct {
	A string `json:"a"`
	B string `json:"b"`
	C string `json:"c"`
}

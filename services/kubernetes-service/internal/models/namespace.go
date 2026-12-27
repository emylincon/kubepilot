package models

// Namespace is the normalised representation of a Kubernetes Namespace.
type Namespace struct {
	ClusterID string            `json:"cluster_id"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	Labels    map[string]string `json:"labels"`
	CreatedAt *string           `json:"created_at"`
}

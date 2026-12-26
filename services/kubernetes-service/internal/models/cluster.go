package models

// ClusterInfo represents normalised metadata and connection status for a Kubernetes cluster.
type ClusterInfo struct {
	ClusterID         string `json:"cluster_id"`
	Name              string `json:"name"`
	KubernetesVersion string `json:"kubernetes_version"`
	Status            string `json:"status"`
	Timestamp         string `json:"timestamp"`
}

// ClusterListResponse is returned by the clusters collection endpoint.
type ClusterListResponse struct {
	Clusters []ClusterInfo `json:"clusters"`
}

package models

// PodLogs is the normalised representation of bounded container logs retrieved from a Pod.
type PodLogs struct {
	ClusterID     string `json:"cluster_id"`
	Namespace     string `json:"namespace"`
	Pod           string `json:"pod"`
	Container     string `json:"container"`
	Previous      bool   `json:"previous"`
	Logs          string `json:"logs"`
	Truncated     bool   `json:"truncated"`
	BytesReturned int    `json:"bytes_returned"`
}

// PodLogsQuery holds validated query parameters for retrieving container logs.
type PodLogsQuery struct {
	Container    string
	Previous     bool
	TailLines    int64
	SinceSeconds *int64
}

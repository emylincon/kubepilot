package models

// Service is the normalised representation of a Kubernetes Service.
type Service struct {
	ClusterID   string            `json:"cluster_id"`
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace"`
	Type        string            `json:"type"`
	ClusterIP   string            `json:"cluster_ip"`
	ExternalIPs []string          `json:"external_ips"`
	Ports       []ServicePort     `json:"ports"`
	Selector    map[string]string `json:"selector"`
	Labels      map[string]string `json:"labels"`
	CreatedAt   *string           `json:"created_at"`
}

// ServicePort is a normalised port exposed by a Kubernetes Service.
type ServicePort struct {
	Name       string `json:"name,omitempty"`
	Protocol   string `json:"protocol"`
	Port       int32  `json:"port"`
	TargetPort string `json:"target_port"`
	NodePort   int32  `json:"node_port,omitempty"`
}

// ServiceEndpoints is the normalised representation of a Kubernetes Service's endpoints.
type ServiceEndpoints struct {
	ClusterID         string           `json:"cluster_id"`
	ServiceName       string           `json:"service_name"`
	Namespace         string           `json:"namespace"`
	ReadyAddresses    int              `json:"ready_addresses"`
	NotReadyAddresses int              `json:"not_ready_addresses"`
	Subsets           []EndpointSubset `json:"subsets"`
}

// EndpointSubset groups ready and not-ready endpoint addresses with the ports they serve.
type EndpointSubset struct {
	Addresses         []EndpointAddress `json:"addresses"`
	NotReadyAddresses []EndpointAddress `json:"not_ready_addresses"`
	Ports             []EndpointPort    `json:"ports"`
}

// EndpointAddress is a single IP address serving a Service endpoint.
type EndpointAddress struct {
	IP       string `json:"ip"`
	NodeName string `json:"node_name,omitempty"`
}

// EndpointPort is a port served by an EndpointSubset.
type EndpointPort struct {
	Name     string `json:"name,omitempty"`
	Port     int32  `json:"port"`
	Protocol string `json:"protocol"`
}

package catalogue

import (
	"sort"
	"strings"
)

// kindAlias maps a non-CRD service, engine, or resource search alias to the
// primary actual CRD kind in the same package that it corresponds to (if any).
type kindAlias struct {
	name string
	kind string
}

// packageKinds maps known crossplane-contrib provider packages to the primary
// actual CRD kinds they ship. Non-CRD service/engine/resource search aliases
// belong in packageAliases so catalogue search never mislabels an alias as a CRD kind.
var packageKinds = map[string][]string{
	// AWS services
	"provider-aws-s3": {
		"Bucket", "BucketPolicy", "BucketObject", "BucketServerSideEncryptionConfiguration",
		"BucketVersioning", "BucketLifecycleConfiguration", "BucketCorsConfiguration",
		"BucketAcl", "BucketPublicAccessBlock", "BucketWebsiteConfiguration", "BucketNotification",
	},
	"provider-aws-rds": {
		"Instance", "Cluster", "SubnetGroup", "ParameterGroup", "OptionGroup",
		"ClusterInstance", "ClusterParameterGroup", "ClusterSnapshot",
	},
	"provider-aws-sqs": {
		"Queue", "QueuePolicy", "QueueRedrivePolicy", "QueueRedriveAllowPolicy",
	},
	"provider-aws-sns": {
		"Topic", "TopicPolicy", "TopicSubscription",
	},
	"provider-aws-dynamodb": {
		"Table", "TableItem", "GlobalTable",
	},
	"provider-aws-iam": {
		"Role", "Policy", "User", "AccessKey", "Group", "InstanceProfile",
		"OpenIDConnectProvider", "RolePolicyAttachment", "UserPolicyAttachment",
		"GroupPolicyAttachment", "ServerCertificate", "ServiceSpecificCredential",
	},
	"provider-aws-ec2": {
		"VPC", "Subnet", "SecurityGroup", "SecurityGroupRule", "RouteTable", "Route",
		"InternetGateway", "NATGateway", "EIP", "Instance", "KeyPair", "NetworkInterface",
		"VPCEndpoint", "VPCPeeringConnection", "TransitGateway", "FlowLog",
	},
	"provider-aws-eks": {
		"Cluster", "NodeGroup", "FargateProfile", "Addon", "IdentityProviderConfig",
		"AccessEntry", "AccessPolicyAssociation",
	},
	"provider-aws-kms": {
		"Key", "Alias", "KeyPolicy", "Grant", "Ciphertext",
	},
	"provider-aws-lambda": {
		"Function", "FunctionUrl", "LayerVersion", "Permission", "EventSourceMapping", "Alias",
	},
	"provider-aws-apigatewayv2": {
		"API", "Route", "Stage", "Integration", "Authorizer", "Deployment", "DomainName", "VPCLink",
	},
	"provider-aws-acm": {
		"Certificate", "CertificateValidation",
	},
	"provider-aws-route53": {
		"Record", "Zone", "HealthCheck", "DelegationSet",
	},
	"provider-aws-elasticache": {
		"Cluster", "ReplicationGroup", "SubnetGroup", "ParameterGroup", "User", "ServerlessCache",
	},
	"provider-aws-secretsmanager": {
		"Secret", "SecretVersion", "SecretPolicy",
	},
	"provider-aws-cloudwatch": {
		"MetricAlarm", "CompositeAlarm", "Dashboard", "LogGroup", "MetricStream",
	},
	"provider-aws-cloudwatchlogs": {
		"Group", "Stream", "MetricFilter", "SubscriptionFilter",
	},
	"provider-aws-efs": {
		"FileSystem", "MountTarget", "AccessPoint", "BackupPolicy",
	},
	"provider-aws-eventbridge": {
		"Rule", "Bus", "Target", "Archive", "Connection",
	},
	"provider-aws-cloudtrail": {
		"Trail", "EventDataStore",
	},
	"provider-aws-cognitoidentityprovider": {
		"UserPool", "UserPoolClient", "UserPoolDomain", "ResourceServer", "UserGroup",
	},
	"provider-aws-ecs": {
		"Cluster", "TaskDefinition", "Service", "CapacityProvider",
	},
	"provider-aws-elasticloadbalancingv2": {
		"LB", "TargetGroup", "Listener", "ListenerRule",
	},
	"provider-aws-elbv2": {
		"LB", "TargetGroup", "Listener", "ListenerRule",
	},
	"provider-aws-cloudfront": {
		"Distribution", "OriginAccessIdentity", "CachePolicy", "ResponseHeadersPolicy",
	},
	"provider-aws-kafka": {
		"Cluster", "Configuration", "ServerlessCluster",
	},

	// GCP services
	"provider-gcp-sql": {
		"DatabaseInstance", "Database", "User", "SSLSubnet", "SSLKey", "BackupRun",
	},
	"provider-gcp-storage": {
		"Bucket", "BucketAccessControl", "BucketIAMMember", "BucketIAMBinding", "BucketObject", "DefaultObjectAccessControl", "HmacKey",
	},
	"provider-gcp-pubsub": {
		"Topic", "Subscription", "TopicIAMMember", "TopicIAMBinding", "SubscriptionIAMMember",
	},
	"provider-gcp-iam": {
		"ServiceAccount", "ServiceAccountKey", "ServiceAccountIAMMember", "WorkloadIdentityPool", "WorkloadIdentityPoolProvider", "CustomRole", "AccessKey",
	},
	"provider-gcp-compute": {
		"Instance", "InstanceGroup", "InstanceTemplate", "Network", "Subnetwork", "Firewall", "Router", "Route", "Disk", "Address", "GlobalAddress", "ForwardingRule", "BackendService", "HealthCheck",
	},
	"provider-gcp-container": {
		"Cluster", "NodePool",
	},
	"provider-gcp-bigquery": {
		"Dataset", "Table", "DatasetAccess", "Job",
	},
	"provider-gcp-cloudfunctions": {
		"Function", "FunctionIAMMember",
	},
	"provider-gcp-cloudrun": {
		"Service", "DomainMapping", "ServiceIAMMember",
	},
	"provider-gcp-kms": {
		"KeyRing", "CryptoKey", "CryptoKeyIAMMember", "SecretCiphertext",
	},
	"provider-gcp-secretmanager": {
		"Secret", "SecretVersion", "SecretIAMMember",
	},
	"provider-gcp-dns": {
		"ManagedZone", "RecordSet", "Policy",
	},
	"provider-gcp-redis": {
		"Instance",
	},
	"provider-gcp-artifact": {
		"Repository", "RepositoryIAMMember",
	},

	// Azure services
	"provider-azure-storage": {
		"Account", "Container", "Blob", "Share", "Queue", "Table",
	},
	"provider-azure-compute": {
		"LinuxVirtualMachine", "WindowsVirtualMachine", "VirtualMachine", "Disk", "Snapshot", "AvailabilitySet", "VirtualMachineScaleSet",
	},
	"provider-azure-network": {
		"VirtualNetwork", "Subnet", "SecurityGroup", "NetworkSecurityGroup", "PublicIP", "NetworkInterface", "RouteTable", "NATGateway",
	},
	"provider-azure-containerservice": {
		"KubernetesCluster", "KubernetesClusterNodePool",
	},
	"provider-azure-cosmosdb": {
		"Account", "SQLDatabase", "SQLContainer", "MongoDatabase", "Table",
	},
	"provider-azure-keyvault": {
		"Vault", "Key", "Secret", "Certificate", "AccessPolicy",
	},
	"provider-azure-dbforpostgresql": {
		"Server", "Database", "FlexibleServer", "Configuration", "FirewallRule",
	},
	"provider-azure-dbformysql": {
		"Server", "Database", "FlexibleServer", "Configuration", "FirewallRule",
	},
	"provider-azure-sql": {
		"Server", "Database", "MSSQLServer", "MSSQLDatabase",
	},
	"provider-azure-servicebus": {
		"Namespace", "Topic", "Queue", "Subscription", "Rule",
	},
	"provider-azure-eventhub": {
		"EventHubNamespace", "EventHub", "ConsumerGroup", "AuthorizationRule",
	},
	"provider-azure-authorization": {
		"RoleAssignment", "RoleDefinition", "UserAssignedIdentity",
	},

	// Native Kubernetes & other ecosystem packages
	"provider-kubernetes": {
		"Object", "ObservedObjectCollection",
	},
	"provider-helm": {
		"Release", "Repository",
	},
	"provider-vault": {
		"Secret", "Policy", "AuthBackend", "DatabaseSecretBackendRole", "PKISecretBackend",
	},
	"provider-kafka": {
		"Topic", "ACL", "User", "Quota",
	},
	"provider-terraform": {
		"Workspace",
	},
	"provider-ansible": {
		"AnsibleRun", "Playbook",
	},
	"provider-cert-manager": {
		"Certificate", "Issuer", "ClusterIssuer",
	},
}

// packageAliases maps packages to non-CRD service, engine, and resource aliases
// that users commonly search for, along with the real CRD kind they correspond to.
var packageAliases = map[string][]kindAlias{
	// AWS services
	"provider-aws-s3": {
		{name: "S3", kind: "Bucket"},
		{name: "S3Bucket", kind: "Bucket"},
	},
	"provider-aws-rds": {
		{name: "DBInstance", kind: "Instance"},
		{name: "DatabaseInstance", kind: "Instance"},
		{name: "RDSInstance", kind: "Instance"},
		{name: "DBCluster", kind: "Cluster"},
		{name: "DBSubnetGroup", kind: "SubnetGroup"},
		{name: "DBParameterGroup", kind: "ParameterGroup"},
		{name: "RDS", kind: "Instance"},
		{name: "Database", kind: "Instance"},
		{name: "PostgreSQL", kind: "Instance"},
		{name: "Postgres", kind: "Instance"},
		{name: "MySQL", kind: "Instance"},
		{name: "MariaDB", kind: "Instance"},
		{name: "Aurora", kind: "Cluster"},
		{name: "SQL", kind: "Instance"},
	},
	"provider-aws-sqs": {
		{name: "SQS", kind: "Queue"},
		{name: "SQSQueue", kind: "Queue"},
	},
	"provider-aws-sns": {
		{name: "SNS", kind: "Topic"},
		{name: "SNSTopic", kind: "Topic"},
	},
	"provider-aws-dynamodb": {
		{name: "DynamoDB", kind: "Table"},
		{name: "DynamoDBTable", kind: "Table"},
	},
	"provider-aws-iam": {
		{name: "IAM"},
		{name: "IAMRole", kind: "Role"},
		{name: "IAMPolicy", kind: "Policy"},
		{name: "IAMUser", kind: "User"},
	},
	"provider-aws-ec2": {
		{name: "EC2"},
	},
	"provider-aws-eks": {
		{name: "EKS", kind: "Cluster"},
		{name: "EKSCluster", kind: "Cluster"},
	},
	"provider-aws-kms": {
		{name: "KMS", kind: "Key"},
		{name: "KMSKey", kind: "Key"},
	},
	"provider-aws-lambda": {
		{name: "Lambda", kind: "Function"},
	},
	"provider-aws-apigatewayv2": {
		{name: "APIGateway", kind: "API"},
	},
	"provider-aws-acm": {
		{name: "ACM", kind: "Certificate"},
		{name: "ACMCertificate", kind: "Certificate"},
	},
	"provider-aws-route53": {
		{name: "Route53"},
		{name: "DNSZone", kind: "Zone"},
		{name: "DNSRecord", kind: "Record"},
	},
	"provider-aws-elasticache": {
		{name: "ElastiCache"},
		{name: "Redis", kind: "ReplicationGroup"},
	},
	"provider-aws-secretsmanager": {
		{name: "SecretsManager", kind: "Secret"},
	},
	"provider-aws-cloudwatch": {
		{name: "CloudWatch"},
	},
	"provider-aws-cloudwatchlogs": {
		{name: "LogGroup", kind: "Group"},
		{name: "LogStream", kind: "Stream"},
		{name: "CloudWatchLogs"},
	},
	"provider-aws-efs": {
		{name: "EFS", kind: "FileSystem"},
	},
	"provider-aws-eventbridge": {
		{name: "EventBridge"},
	},
	"provider-aws-cloudtrail": {
		{name: "CloudTrail", kind: "Trail"},
	},
	"provider-aws-cognitoidentityprovider": {
		{name: "Cognito", kind: "UserPool"},
	},
	"provider-aws-ecs": {
		{name: "ECS"},
	},
	"provider-aws-elasticloadbalancingv2": {
		{name: "LoadBalancer", kind: "LB"},
		{name: "ALB", kind: "LB"},
		{name: "NLB", kind: "LB"},
		{name: "ELB", kind: "LB"},
	},
	"provider-aws-elbv2": {
		{name: "LoadBalancer", kind: "LB"},
		{name: "ALB", kind: "LB"},
		{name: "NLB", kind: "LB"},
		{name: "ELB", kind: "LB"},
	},
	"provider-aws-cloudfront": {
		{name: "CloudFront", kind: "Distribution"},
	},
	"provider-aws-kafka": {
		{name: "MSK", kind: "Cluster"},
		{name: "Kafka", kind: "Cluster"},
	},

	// GCP services
	"provider-gcp-sql": {
		{name: "CloudSQL", kind: "DatabaseInstance"},
		{name: "CloudSQLInstance", kind: "DatabaseInstance"},
		{name: "Instance", kind: "DatabaseInstance"},
		{name: "SQL", kind: "DatabaseInstance"},
		{name: "PostgreSQL", kind: "DatabaseInstance"},
		{name: "Postgres", kind: "DatabaseInstance"},
		{name: "MySQL", kind: "DatabaseInstance"},
	},
	"provider-gcp-storage": {
		{name: "GCS", kind: "Bucket"},
		{name: "GCSBucket", kind: "Bucket"},
	},
	"provider-gcp-pubsub": {
		{name: "PubSub"},
		{name: "PubSubTopic", kind: "Topic"},
		{name: "PubSubSubscription", kind: "Subscription"},
	},
	"provider-gcp-iam": {
		{name: "IAM"},
	},
	"provider-gcp-compute": {
		{name: "Compute"},
		{name: "GCE"},
	},
	"provider-gcp-container": {
		{name: "GKECluster", kind: "Cluster"},
		{name: "GKE", kind: "Cluster"},
		{name: "Container"},
	},
	"provider-gcp-bigquery": {
		{name: "BigQuery"},
	},
	"provider-gcp-cloudfunctions": {
		{name: "CloudFunctions", kind: "Function"},
	},
	"provider-gcp-cloudrun": {
		{name: "CloudRun", kind: "Service"},
	},
	"provider-gcp-kms": {
		{name: "KMS"},
	},
	"provider-gcp-secretmanager": {
		{name: "SecretManager", kind: "Secret"},
	},
	"provider-gcp-dns": {
		{name: "DNS"},
		{name: "Record", kind: "RecordSet"},
	},
	"provider-gcp-redis": {
		{name: "Redis", kind: "Instance"},
		{name: "Memorystore", kind: "Instance"},
	},
	"provider-gcp-artifact": {
		{name: "ArtifactRegistry", kind: "Repository"},
	},

	// Azure services
	"provider-azure-storage": {
		{name: "StorageAccount", kind: "Account"},
		{name: "Storage"},
		{name: "AzureStorage"},
	},
	"provider-azure-compute": {
		{name: "VM", kind: "LinuxVirtualMachine"},
	},
	"provider-azure-network": {
		{name: "VNet", kind: "VirtualNetwork"},
		{name: "NSG", kind: "NetworkSecurityGroup"},
	},
	"provider-azure-containerservice": {
		{name: "AKSCluster", kind: "KubernetesCluster"},
		{name: "AKS", kind: "KubernetesCluster"},
	},
	"provider-azure-cosmosdb": {
		{name: "CosmosDB", kind: "Account"},
	},
	"provider-azure-keyvault": {
		{name: "KeyVault", kind: "Vault"},
	},
	"provider-azure-dbforpostgresql": {
		{name: "PostgreSQL", kind: "FlexibleServer"},
		{name: "Postgres", kind: "FlexibleServer"},
	},
	"provider-azure-dbformysql": {
		{name: "MySQL", kind: "FlexibleServer"},
	},
	"provider-azure-sql": {
		{name: "SQLServer", kind: "MSSQLServer"},
		{name: "AzureSQL"},
	},
	"provider-azure-servicebus": {
		{name: "ServiceBus", kind: "Namespace"},
	},
	"provider-azure-eventhub": {
		{name: "EventHubs", kind: "EventHub"},
	},

	// Native Kubernetes & other ecosystem packages
	"provider-kubernetes": {
		{name: "Deployment", kind: "Object"},
		{name: "Service", kind: "Object"},
		{name: "ConfigMap", kind: "Object"},
		{name: "Secret", kind: "Object"},
		{name: "Namespace", kind: "Object"},
		{name: "ServiceAccount", kind: "Object"},
		{name: "Ingress", kind: "Object"},
		{name: "StatefulSet", kind: "Object"},
		{name: "DaemonSet", kind: "Object"},
		{name: "Job", kind: "Object"},
		{name: "CronJob", kind: "Object"},
		{name: "PersistentVolumeClaim", kind: "Object"},
		{name: "ClusterRole", kind: "Object"},
		{name: "ClusterRoleBinding", kind: "Object"},
		{name: "Role", kind: "Object"},
		{name: "RoleBinding", kind: "Object"},
	},
	"provider-helm": {
		{name: "HelmRelease", kind: "Release"},
	},
	"provider-vault": {
		{name: "VaultSecret", kind: "Secret"},
	},
	"provider-kafka": {
		{name: "KafkaTopic", kind: "Topic"},
	},
	"provider-cert-manager": {
		{name: "CertManager"},
	},
}

var (
	// kindToPackages maps lowercase kind/alias names to the list of packages serving them.
	kindToPackages map[string][]string
)

func init() {
	seen := make(map[string]map[string]bool)
	addKind := func(norm, pkg string) {
		if seen[norm] == nil {
			seen[norm] = make(map[string]bool)
		}
		if !seen[norm][pkg] {
			seen[norm][pkg] = true
		}
	}
	for pkg, kinds := range packageKinds {
		for _, k := range kinds {
			addKind(strings.ToLower(k), pkg)
		}
	}
	for pkg, aliases := range packageAliases {
		for _, a := range aliases {
			addKind(strings.ToLower(a.name), pkg)
		}
	}
	kindToPackages = make(map[string][]string, len(seen))
	for k, pkgs := range seen {
		list := make([]string, 0, len(pkgs))
		for pkg := range pkgs {
			list = append(list, pkg)
		}
		sort.Strings(list)
		kindToPackages[k] = list
	}
}

// Kinds returns the list of known CRD kinds and service aliases served by pkgName.
func Kinds(pkgName string) []string {
	kinds := packageKinds[pkgName]
	aliases := packageAliases[pkgName]
	if len(kinds) == 0 && len(aliases) == 0 {
		return nil
	}
	out := make([]string, 0, len(kinds)+len(aliases))
	out = append(out, kinds...)
	for _, a := range aliases {
		out = append(out, a.name)
	}
	return out
}

// PackagesForKind returns the package names that serve the given kind or alias name.
func PackagesForKind(kindName string) []string {
	norm := strings.ToLower(kindName)
	if pkgs, ok := kindToPackages[norm]; ok {
		out := make([]string, len(pkgs))
		copy(out, pkgs)
		return out
	}
	return nil
}

// Matches reports whether p matches the search query q.
// It checks name, description, and the indexed kinds and aliases served by p.
func Matches(p Provider, q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(p.Name), q) {
		return true
	}
	if strings.Contains(strings.ToLower(p.Description), q) {
		return true
	}
	for _, k := range packageKinds[p.Name] {
		if strings.Contains(strings.ToLower(k), q) {
			return true
		}
	}
	for _, a := range packageAliases[p.Name] {
		if strings.Contains(strings.ToLower(a.name), q) {
			return true
		}
	}
	// Check if the query is a kind that maps to this package
	for _, pkg := range kindToPackages[q] {
		if pkg == p.Name {
			return true
		}
	}
	return false
}

func matchByQuery[T any](items []T, q string, name func(T) string) (T, bool) {
	var zero T
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return zero, false
	}
	for _, item := range items {
		if strings.EqualFold(name(item), q) {
			return item, true
		}
	}
	for _, item := range items {
		if strings.Contains(strings.ToLower(name(item)), q) {
			return item, true
		}
	}
	return zero, false
}

// MatchedKind returns the actual CRD kind served by p that matches q, if any.
// Exact (case-insensitive) matches are preferred over substring matches.
// Returns "" if q is empty or no actual CRD kind matches (non-CRD aliases are
// returned by MatchedAlias instead).
func MatchedKind(p Provider, q string) string {
	k, ok := matchByQuery(packageKinds[p.Name], q, func(k string) string { return k })
	if !ok {
		return ""
	}
	return k
}

// MatchedAlias returns the non-CRD service, engine, or resource alias for p
// that matches q along with the primary real CRD kind it corresponds to (if known).
// Returns ("", "") if an actual CRD kind matches q or no alias matches.
// Exact (case-insensitive) matches are preferred over substring matches.
func MatchedAlias(p Provider, q string) (alias, kind string) {
	if MatchedKind(p, q) != "" {
		return "", ""
	}
	a, ok := matchByQuery(packageAliases[p.Name], q, func(a kindAlias) string { return a.name })
	if !ok {
		return "", ""
	}
	return a.name, a.kind
}

// Search filters entries according to query and type ("provider", "function", or "").
func Search(entries []Provider, query, typ string) []Provider {
	query = strings.ToLower(strings.TrimSpace(query))
	typ = strings.ToLower(strings.TrimSpace(typ))
	if typ != "" && typ != "provider" && typ != "function" {
		return nil
	}

	out := make([]Provider, 0, len(entries))
	for _, e := range entries {
		isFn := strings.HasPrefix(e.Name, "function-")
		if typ == "function" && !isFn {
			continue
		}
		if typ == "provider" && isFn {
			continue
		}
		if query == "" || Matches(e, query) {
			if query != "" {
				e.MatchedKind = MatchedKind(e, query)
				if e.MatchedKind == "" {
					e.MatchedAlias, e.MatchedAliasKind = MatchedAlias(e, query)
				}
			}
			out = append(out, e)
		}
	}
	return out
}

package costfluent

// ProviderKey names what a provider connection connects to, spelled as the Public API sends and
// accepts it. The set grows with new connectors, so a client should tolerate a key it does not
// list. TestProviderKeysMatchTheContract holds this list to the API's declared values.
type ProviderKey string

const (
	ProviderKeyAws             ProviderKey = "aws"
	ProviderKeyAzure           ProviderKey = "azure"
	ProviderKeyGcp             ProviderKey = "gcp"
	ProviderKeyOracle          ProviderKey = "oracle"
	ProviderKeyAlibaba         ProviderKey = "alibaba"
	ProviderKeyIbm             ProviderKey = "ibm"
	ProviderKeyDigitalOcean    ProviderKey = "digitalOcean"
	ProviderKeyLinode          ProviderKey = "linode"
	ProviderKeyVultr           ProviderKey = "vultr"
	ProviderKeyHetzner         ProviderKey = "hetzner"
	ProviderKeyTCloudPublic    ProviderKey = "tCloudPublic"
	ProviderKeyUpCloud         ProviderKey = "upCloud"
	ProviderKeyGcore           ProviderKey = "gcore"
	ProviderKeyLeaseweb        ProviderKey = "leaseweb"
	ProviderKeyOvh             ProviderKey = "ovh"
	ProviderKeyScaleway        ProviderKey = "scaleway"
	ProviderKeyIonos           ProviderKey = "ionos"
	ProviderKeyCoreWeave       ProviderKey = "coreWeave"
	ProviderKeyKubernetes      ProviderKey = "kubernetes"
	ProviderKeyOpenShift       ProviderKey = "openShift"
	ProviderKeyRancher         ProviderKey = "rancher"
	ProviderKeyDatabricks      ProviderKey = "databricks"
	ProviderKeySnowflake       ProviderKey = "snowflake"
	ProviderKeySnowflakeFocus  ProviderKey = "snowflakeFocus"
	ProviderKeyBigQuery        ProviderKey = "bigQuery"
	ProviderKeyRedshift        ProviderKey = "redshift"
	ProviderKeyFirebolt        ProviderKey = "firebolt"
	ProviderKeyStarburst       ProviderKey = "starburst"
	ProviderKeyMongoDbAtlas    ProviderKey = "mongoDbAtlas"
	ProviderKeyPlanetScale     ProviderKey = "planetScale"
	ProviderKeyCockroachDb     ProviderKey = "cockroachDb"
	ProviderKeyRedis           ProviderKey = "redis"
	ProviderKeySupabase        ProviderKey = "supabase"
	ProviderKeyNeon            ProviderKey = "neon"
	ProviderKeyFauna           ProviderKey = "fauna"
	ProviderKeyTimescale       ProviderKey = "timescale"
	ProviderKeyClickHouseCloud ProviderKey = "clickHouseCloud"
	ProviderKeyAiven           ProviderKey = "aiven"
	ProviderKeyDatadog         ProviderKey = "datadog"
	ProviderKeyNewRelic        ProviderKey = "newRelic"
	ProviderKeySplunk          ProviderKey = "splunk"
	ProviderKeyElastic         ProviderKey = "elastic"
	ProviderKeyGrafana         ProviderKey = "grafana"
	ProviderKeyDynatrace       ProviderKey = "dynatrace"
	ProviderKeyHoneycomb       ProviderKey = "honeycomb"
	ProviderKeyCoralogix       ProviderKey = "coralogix"
	ProviderKeyConfluent       ProviderKey = "confluent"
	ProviderKeyKafka           ProviderKey = "kafka"
	ProviderKeyPulsar          ProviderKey = "pulsar"
	ProviderKeyTemporalCloud   ProviderKey = "temporalCloud"
	ProviderKeyCloudflare      ProviderKey = "cloudflare"
	ProviderKeyFastly          ProviderKey = "fastly"
	ProviderKeyAkamai          ProviderKey = "akamai"
	ProviderKeyCloudFront      ProviderKey = "cloudFront"
	ProviderKeyBunny           ProviderKey = "bunny"
	ProviderKeyGitHub          ProviderKey = "gitHub"
	ProviderKeyGitLab          ProviderKey = "gitLab"
	ProviderKeyCircleCi        ProviderKey = "circleCi"
	ProviderKeyBuildkite       ProviderKey = "buildkite"
	ProviderKeyCodefresh       ProviderKey = "codefresh"
	ProviderKeyVercel          ProviderKey = "vercel"
	ProviderKeyNetlify         ProviderKey = "netlify"
	ProviderKeyRailway         ProviderKey = "railway"
	ProviderKeyRender          ProviderKey = "render"
	ProviderKeyFly             ProviderKey = "fly"
	ProviderKeyHeroku          ProviderKey = "heroku"
	ProviderKeyCleverCloud     ProviderKey = "cleverCloud"
	ProviderKeyScalingo        ProviderKey = "scalingo"
	ProviderKeyUpsun           ProviderKey = "upsun"
	ProviderKeyOpenAi          ProviderKey = "openAi"
	ProviderKeyAnthropic       ProviderKey = "anthropic"
	ProviderKeyHuggingFace     ProviderKey = "huggingFace"
	ProviderKeyCohere          ProviderKey = "cohere"
	ProviderKeyReplicate       ProviderKey = "replicate"
	ProviderKeyAzureOpenAi     ProviderKey = "azureOpenAi"
	ProviderKeyAwsBedrock      ProviderKey = "awsBedrock"
	ProviderKeyVertexAi        ProviderKey = "vertexAi"
	ProviderKeyCursor          ProviderKey = "cursor"
	ProviderKeyOpenRouter      ProviderKey = "openRouter"
	ProviderKeyMistral         ProviderKey = "mistral"
	ProviderKeyDeepl           ProviderKey = "deepl"
	ProviderKeyTwilio          ProviderKey = "twilio"
	ProviderKeySendGrid        ProviderKey = "sendGrid"
	ProviderKeyMailgun         ProviderKey = "mailgun"
	ProviderKeySalesforce      ProviderKey = "salesforce"
	ProviderKeyAtlassian       ProviderKey = "atlassian"
	ProviderKeySlack           ProviderKey = "slack"
	ProviderKeyZoom            ProviderKey = "zoom"
	ProviderKeyRamp            ProviderKey = "ramp"
	ProviderKeyElevenLabs      ProviderKey = "elevenLabs"
	ProviderKeyFireworksAi     ProviderKey = "fireworksAi"
	ProviderKeyTogetherAi      ProviderKey = "togetherAi"
	ProviderKeyXAi             ProviderKey = "xAi"
	ProviderKeyDeepgram        ProviderKey = "deepgram"
	ProviderKeyBaseten         ProviderKey = "baseten"
	ProviderKeyCartesia        ProviderKey = "cartesia"
	ProviderKeyBytePlus        ProviderKey = "bytePlus"
	ProviderKeyKlingAi         ProviderKey = "klingAi"
	ProviderKeyLiteLlm         ProviderKey = "liteLlm"
	ProviderKeyMetronome       ProviderKey = "metronome"
	ProviderKeyAmplitude       ProviderKey = "amplitude"
	ProviderKeyGoogleSheets    ProviderKey = "googleSheets"
	ProviderKeyTsuga           ProviderKey = "tsuga"
	ProviderKeyBigQueryTable   ProviderKey = "bigQueryTable"
	ProviderKeyParquetFiles    ProviderKey = "parquetFiles"
	ProviderKeyCustom          ProviderKey = "custom"
	ProviderKeyFocusExport     ProviderKey = "focusExport"
	ProviderKeyCloudKitty      ProviderKey = "cloudKitty"
)

// ProviderKeys returns every key the Public API declares, in the contract's order.
func ProviderKeys() []ProviderKey {
	return []ProviderKey{
		ProviderKeyAws,
		ProviderKeyAzure,
		ProviderKeyGcp,
		ProviderKeyOracle,
		ProviderKeyAlibaba,
		ProviderKeyIbm,
		ProviderKeyDigitalOcean,
		ProviderKeyLinode,
		ProviderKeyVultr,
		ProviderKeyHetzner,
		ProviderKeyTCloudPublic,
		ProviderKeyUpCloud,
		ProviderKeyGcore,
		ProviderKeyLeaseweb,
		ProviderKeyOvh,
		ProviderKeyScaleway,
		ProviderKeyIonos,
		ProviderKeyCoreWeave,
		ProviderKeyKubernetes,
		ProviderKeyOpenShift,
		ProviderKeyRancher,
		ProviderKeyDatabricks,
		ProviderKeySnowflake,
		ProviderKeySnowflakeFocus,
		ProviderKeyBigQuery,
		ProviderKeyRedshift,
		ProviderKeyFirebolt,
		ProviderKeyStarburst,
		ProviderKeyMongoDbAtlas,
		ProviderKeyPlanetScale,
		ProviderKeyCockroachDb,
		ProviderKeyRedis,
		ProviderKeySupabase,
		ProviderKeyNeon,
		ProviderKeyFauna,
		ProviderKeyTimescale,
		ProviderKeyClickHouseCloud,
		ProviderKeyAiven,
		ProviderKeyDatadog,
		ProviderKeyNewRelic,
		ProviderKeySplunk,
		ProviderKeyElastic,
		ProviderKeyGrafana,
		ProviderKeyDynatrace,
		ProviderKeyHoneycomb,
		ProviderKeyCoralogix,
		ProviderKeyConfluent,
		ProviderKeyKafka,
		ProviderKeyPulsar,
		ProviderKeyTemporalCloud,
		ProviderKeyCloudflare,
		ProviderKeyFastly,
		ProviderKeyAkamai,
		ProviderKeyCloudFront,
		ProviderKeyBunny,
		ProviderKeyGitHub,
		ProviderKeyGitLab,
		ProviderKeyCircleCi,
		ProviderKeyBuildkite,
		ProviderKeyCodefresh,
		ProviderKeyVercel,
		ProviderKeyNetlify,
		ProviderKeyRailway,
		ProviderKeyRender,
		ProviderKeyFly,
		ProviderKeyHeroku,
		ProviderKeyCleverCloud,
		ProviderKeyScalingo,
		ProviderKeyUpsun,
		ProviderKeyOpenAi,
		ProviderKeyAnthropic,
		ProviderKeyHuggingFace,
		ProviderKeyCohere,
		ProviderKeyReplicate,
		ProviderKeyAzureOpenAi,
		ProviderKeyAwsBedrock,
		ProviderKeyVertexAi,
		ProviderKeyCursor,
		ProviderKeyOpenRouter,
		ProviderKeyMistral,
		ProviderKeyDeepl,
		ProviderKeyTwilio,
		ProviderKeySendGrid,
		ProviderKeyMailgun,
		ProviderKeySalesforce,
		ProviderKeyAtlassian,
		ProviderKeySlack,
		ProviderKeyZoom,
		ProviderKeyRamp,
		ProviderKeyElevenLabs,
		ProviderKeyFireworksAi,
		ProviderKeyTogetherAi,
		ProviderKeyXAi,
		ProviderKeyDeepgram,
		ProviderKeyBaseten,
		ProviderKeyCartesia,
		ProviderKeyBytePlus,
		ProviderKeyKlingAi,
		ProviderKeyLiteLlm,
		ProviderKeyMetronome,
		ProviderKeyAmplitude,
		ProviderKeyGoogleSheets,
		ProviderKeyTsuga,
		ProviderKeyBigQueryTable,
		ProviderKeyParquetFiles,
		ProviderKeyCustom,
		ProviderKeyFocusExport,
		ProviderKeyCloudKitty,
	}
}

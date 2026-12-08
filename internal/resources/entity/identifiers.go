package entity

import (
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// pathAttr is the attribute for the synq_path arm of synq.entities.v1.Identifier.
const pathAttr = "path"

// arm is one arm of the oneof synq.entities.v1.Identifier.id that the data
// source accepts. The attribute name is the proto field name of the arm, and
// its nested attributes are the fields of the arm message.
type arm struct {
	name        string
	description string
	fields      map[string]string // field name -> description
}

// The descriptions are the proto field comments in simplified form. Every
// field of an arm message must have a description: a test checks it.
var arms = []arm{
	{"bigquery_table", "A BigQuery table.", map[string]string{
		"project": "The BigQuery project.",
		"dataset": "The BigQuery dataset id.",
		"table":   "The BigQuery table name.",
	}},
	{"snowflake_table", "A Snowflake table.", map[string]string{
		"account":  "The Snowflake account.",
		"database": "The Snowflake database.",
		"schema":   "The Snowflake schema.",
		"table":    "The Snowflake table.",
	}},
	{"redshift_table", "A Redshift table.", map[string]string{
		"cluster": "The host of the Redshift endpoint, as in the connection, for example " +
			"`my-cluster.abc123.eu-west-1.redshift.amazonaws.com`. The server ignores a port suffix. " +
			"The cluster name alone is not sufficient.",
		"database": "The Redshift database.",
		"schema":   "The Redshift schema.",
		"table":    "The Redshift table.",
	}},
	{"postgres_table", "A Postgres table.", map[string]string{
		"host":     "The Postgres host name, without the port.",
		"database": "The Postgres database.",
		"schema":   "The Postgres schema.",
		"table":    "The Postgres table.",
	}},
	{"mysql_table", "A MySQL table.", map[string]string{
		"host":   "The MySQL host name, without the port.",
		"schema": "The MySQL database.",
		"table":  "The MySQL table.",
	}},
	{"clickhouse_table", "A ClickHouse table.", map[string]string{
		"host":   "The ClickHouse host name, without the port.",
		"schema": "The ClickHouse database.",
		"table":  "The ClickHouse table.",
	}},
	{"databricks_table", "A Databricks table or view.", map[string]string{
		"workspace": "The host name of the Databricks workspace, for example `adb-1234567890123456.7.azuredatabricks.net`. " +
			"The server also accepts the workspace URL and the normalized form, for example `adb_1234567890123456`.",
		"catalog": "The Databricks catalog, as Databricks names it, for example `dev`.",
		"schema":  "The Databricks schema.",
		"table":   "The Databricks table or view.",
	}},
	{"trino_table", "A Trino table or view.", map[string]string{
		"host":    "The host name of the Trino instance.",
		"catalog": "The Trino catalog.",
		"schema":  "The Trino schema.",
		"table":   "The Trino table or view.",
	}},
	{"mssql_table", "A SQL Server table or view.", map[string]string{
		"host":     "The host name of the SQL Server instance.",
		"database": "The SQL Server database.",
		"schema":   "The SQL Server schema, for example `dbo`.",
		"table":    "The SQL Server table or view.",
	}},
	{"oracle_table", "An Oracle table or view.", map[string]string{
		"host":         "The host name of the Oracle instance.",
		"service_name": "The Oracle service name (PDB).",
		"schema":       "The Oracle schema, that is the user that owns the table.",
		"table":        "The Oracle table or view.",
	}},
	{"athena_table", "An Amazon Athena (Glue) table or view.", map[string]string{
		"instance": "The AWS account and region of the Athena workgroup, as `<account-id>.<region>`, " +
			"for example `123456789012.eu-west-1`.",
		"catalog":  "The Glue Data Catalog name. Usually `AwsDataCatalog`.",
		"database": "The Glue database.",
		"table":    "The Glue table or view.",
	}},
	{"fabric_table", "A Microsoft Fabric table or view.", map[string]string{
		"instance":     "The SQL analytics endpoint host of the workspace, for example `<workspace-id>.datawarehouse.fabric.microsoft.com`.",
		"database":     "The Fabric warehouse or lakehouse.",
		"schema":       "The schema in the database.",
		"table":        "The table or view.",
		"workspace_id": "The Fabric workspace GUID. Optional: it does not change how the identifier resolves.",
		"tenant_id":    "The Entra (Azure AD) tenant GUID. Optional: it does not change how the identifier resolves.",
	}},
	{"db2_table", "An IBM Db2 LUW table or view.", map[string]string{
		"host":     "The host name of the Db2 server.",
		"database": "The database name or alias, as in `CONNECT TO <database>`.",
		"schema":   "The Db2 schema, for example `DB2INST1`.",
		"table":    "The Db2 table or view.",
	}},
	{"dbt_core_node", "A node of a dbt Core project, for example a model or a test.", map[string]string{
		"integration_id": "The identifier of the dbt Core project. Usually the id of the Coalesce Quality integration, " +
			"but it can also be the dbt project name. Use it as an opaque string.",
		"node_id": "The dbt `node_id` of the node, for example `model.shop.orders`.",
	}},
	{"dbt_cloud_node", "A node of a dbt Cloud project, for example a model or a test.", map[string]string{
		"account_id": "The dbt Cloud account id.",
		"project_id": "The dbt Cloud project id.",
		"node_id":    "The dbt `node_id` of the node, for example `model.shop.orders`.",
	}},
	{"sql_mesh_model", "A SQLMesh model.", map[string]string{
		"integration_id": "The id of the Coalesce Quality integration of the SQLMesh project.",
		"fqn":            "The fully qualified name of the SQLMesh model.",
	}},
	{"airflow_dag", "An Airflow DAG.", map[string]string{
		"integration_id": "The id of the Coalesce Quality integration of the Airflow instance.",
		"dag_id":         "The Airflow `dag_id` of the DAG.",
	}},
	{"airflow_task", "An Airflow task in a DAG.", map[string]string{
		"integration_id": "The id of the Coalesce Quality integration of the Airflow instance.",
		"dag_id":         "The Airflow `dag_id` of the DAG.",
		"task_id":        "The Airflow `task_id` of the task in the DAG.",
	}},
	{"custom", "A custom asset.", map[string]string{
		"id": "The id of the custom asset. It is unique among the custom assets.",
	}},
	{"external_id", "An asset by the name that another system gives it.", map[string]string{
		"external_system": "The namespace of the id, for example `cube_view_name`.",
		"external_id":     "The id of the asset in the namespace, as the docs of the integration spell it.",
	}},
}

var identifierFields = (&entitiesv1.Identifier{}).ProtoReflect().Descriptor().Fields()

// armDescriptor returns the field of synq.entities.v1.Identifier for the arm.
func armDescriptor(name string) protoreflect.FieldDescriptor {
	return identifierFields.ByName(protoreflect.Name(name))
}

// armNames returns the names of all the identifier attributes, path first.
func armNames() []string {
	names := []string{pathAttr}
	for _, a := range arms {
		names = append(names, a.name)
	}
	return names
}

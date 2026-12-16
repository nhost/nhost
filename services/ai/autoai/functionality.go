package autoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/nhost/nhost/services/ai/hasura"
)

var (
	errDeployFunctionSQL = errors.New("failed to execute function deployment SQL")
	errRemoveFunctionSQL = errors.New("failed to execute function removal SQL")
)

// runFunctionSQL runs sql through Hasura and returns failure if it fails. It
// never logs or returns the SQL or Hasura's response body: the deployed search
// function embeds the webhook secret, and Hasura repeats the failing statement
// in its error response.
func (ai *AutoAI) runFunctionSQL(
	ctx context.Context,
	sql string,
	schemaName string,
	failure error,
	logger *slog.Logger,
) error {
	logger = logger.With(slog.String("schema", schemaName))
	logger.DebugContext(ctx, "running function SQL")

	if _, err := ai.hasuraClient.RunSQL(ctx, sql, false); err != nil {
		if requestErr, ok := errors.AsType[*hasura.RequestError](err); ok {
			logger = logger.With(slog.Int("hasura_status", requestErr.StatusCode))

			var body struct {
				Code string `json:"code"`
			}
			if json.Unmarshal(requestErr.Body, &body) == nil && body.Code != "" {
				logger = logger.With(slog.String("hasura_code", body.Code))
			}
		} else {
			// Errors other than a Hasura response (connection, encoding) never
			// contain the request body.
			logger = logger.With(slog.String("error", err.Error()))
		}

		logger.ErrorContext(ctx, failure.Error())

		return failure
	}

	return nil
}

func (ai *AutoAI) deployFunctionality(
	ctx context.Context,
	fnName string,
	schemaName string,
	tpl string,
	args map[string]string,
	logger *slog.Logger,
) error {
	logger = logger.With(slog.String("function", fnName))
	logger.InfoContext(ctx, "deploying similar functionality")

	fnCode, err := renderTemplate(tpl, args)
	if err != nil {
		logger.ErrorContext(ctx, "failed to render template", slog.String("error", err.Error()))
		return fmt.Errorf("failed to render template: %w", err)
	}

	if err := ai.runFunctionSQL(
		ctx, fnCode, schemaName, errDeployFunctionSQL, logger,
	); err != nil {
		return err
	}

	logger.InfoContext(ctx, "tracking function")

	if err := ai.hasuraClient.TrackFunction(ctx, schemaName, fnName); err != nil {
		var reqErr *hasura.MetadataRequestError
		if errors.As(err, &reqErr) && reqErr.Body.Code == hasura.ErrorCodeAlreadyTracked {
			return nil
		}

		logger.ErrorContext(ctx, "failed to track function", slog.String("error", err.Error()))

		return fmt.Errorf("failed to track function: %w", err)
	}

	return nil
}

func (ai *AutoAI) removeFunctionality(
	ctx context.Context,
	fnName string,
	schemaName string,
	logger *slog.Logger,
) error {
	logger = logger.With(slog.String("function", fnName))
	logger.InfoContext(ctx, "removing similar functionality")

	logger.InfoContext(ctx, "untracking function")

	if err := ai.hasuraClient.UntrackFunction(ctx, schemaName, fnName); err != nil {
		logger.ErrorContext(ctx, "failed to untrack function", slog.String("error", err.Error()))
		return fmt.Errorf("failed to untrack function: %w", err)
	}

	logger.InfoContext(ctx, "dropping function")

	fnCode := fmt.Sprintf("DROP FUNCTION IF EXISTS %s;", fnName)

	return ai.runFunctionSQL(ctx, fnCode, schemaName, errRemoveFunctionSQL, logger)
}

//nolint:unqueryvet
const tplSimilar = `DROP FUNCTION IF EXISTS {{ .FnName }};

CREATE OR REPLACE FUNCTION
{{ .Schema }}.{{ .FnName }}({{ .IDColumn }} {{ .IDType }}, amount integer, maxDistance float DEFAULT 1.0)
RETURNS SETOF {{ .Schema }}.{{ .Table }} AS $$
    SELECT * FROM {{ .Schema }}.{{ .Table }} AS t1
        WHERE t1.{{ .IDColumn }} != $1
        AND t1.{{ .EmbeddingsColumn }} <=> (
            SELECT {{ .EmbeddingsColumn }}
            FROM {{ .Schema }}.{{ .Table }} AS t2
            WHERE t2.{{ .IDColumn }} = $1
        ) <= maxDistance
        ORDER BY t1.{{ .EmbeddingsColumn }} <=> (
            SELECT {{ .EmbeddingsColumn }}
            FROM {{ .Schema }}.{{ .Table }} AS t2
            WHERE t2.{{ .IDColumn }} = $1
        )
        LIMIT $2;
$$ LANGUAGE sql STABLE;`

func (ai *AutoAI) DeploySimilarFunctionality(
	ctx context.Context,
	config *hasura.AiAutoEmbeddingsConfigurationFragment,
	pkInfo []hasura.PKInformation,
	logger *slog.Logger,
) error {
	fnName := "ai_similar_" + config.GetName()

	args := map[string]string{
		"FnName":           fnName,
		"Schema":           config.GetSchemaName(),
		"Table":            config.GetTableName(),
		"IDType":           pkInfo[0].DataType,
		"IDColumn":         pkInfo[0].ColumnName,
		"EmbeddingsColumn": config.GetColumnName(),
	}
	if err := ai.deployFunctionality(
		ctx, fnName, config.GetSchemaName(), tplSimilar, args, logger,
	); err != nil {
		return fmt.Errorf("failed to deploy similar functionality: %w", err)
	}

	return nil
}

func (ai *AutoAI) RemoveSimilarFunctionality(
	ctx context.Context,
	config *hasura.AiAutoEmbeddingsConfigurationFragment,
	logger *slog.Logger,
) error {
	fnName := "ai_similar_" + config.GetName()
	if err := ai.removeFunctionality(
		ctx, fnName, config.GetSchemaName(), logger,
	); err != nil {
		return fmt.Errorf("failed to remove similar functionality: %w", err)
	}

	return nil
}

//nolint:unqueryvet
const tplSearch = `DROP FUNCTION IF EXISTS {{ .FnName }};
CREATE OR REPLACE FUNCTION
{{ .Schema }}.{{ .FnName }}(query text, amount integer, maxDistance float DEFAULT 1.0)
RETURNS SETOF {{ .Schema }}.{{ .Table }} AS $$
DECLARE
    emb text;
BEGIN
    PERFORM http_set_curlopt('CURLOPT_TIMEOUT_MS', '5000');
    PERFORM http_set_curlopt('CURLOPT_CONNECTTIMEOUT_MS', '5000');

    SELECT content::json->'embeddings' FROM http(
        (
            'POST',
            '{{ .AIURL }}',
            ARRAY[http_header('X-AI-Webhook-Secret','{{ .WebhookSecret }}')],
            'application/json',
            jsonb_build_object(
                'query', query,
                'provider', '{{ .Provider }}',
                'model', '{{ .Model }}',
                'dimensions', {{ .Dimensions }}
            )
        )::http_request
    )
    INTO emb;

    IF EMB IS NULL THEN
        RAISE EXCEPTION 'couldn''t get embeddings for the search';
    END IF;

    RETURN QUERY
        SELECT * FROM {{ .Schema }}.{{ .Table }} AS t
            WHERE t.{{ .EmbeddingsColumn }} <=> emb::vector <= maxDistance
            ORDER BY t.{{ .EmbeddingsColumn }} <=> emb::vector
            LIMIT amount;
END;
$$ LANGUAGE plpgsql STABLE;`

func (ai *AutoAI) DeploySearchFunctionality(
	ctx context.Context,
	config *hasura.AiAutoEmbeddingsConfigurationFragment,
	pkInfo []hasura.PKInformation,
	logger *slog.Logger,
) error {
	fnName := "ai_search_" + config.GetName()

	args := map[string]string{
		"FnName":           fnName,
		"Schema":           config.GetSchemaName(),
		"Table":            config.GetTableName(),
		"IDType":           pkInfo[0].DataType,
		"IDColumn":         pkInfo[0].ColumnName,
		"Provider":         sqlString(config.GetProvider()),
		"Model":            sqlString(config.GetModel()),
		"Dimensions":       "NULL::integer",
		"EmbeddingsColumn": config.GetColumnName(),
		"AIURL":            ai.aiBaseURL + "/v1/webhooks/generate-embeddings",
		"WebhookSecret":    ai.webhookSecret,
	}
	if dimensions := config.GetDimensions(); dimensions != nil {
		args["Dimensions"] = strconv.FormatInt(*dimensions, 10)
	}

	if err := ai.deployFunctionality(
		ctx, fnName, config.GetSchemaName(), tplSearch, args, logger,
	); err != nil {
		return fmt.Errorf("failed to deploy search functionality: %w", err)
	}

	return nil
}

func (ai *AutoAI) RemoveSearchFunctionality(
	ctx context.Context,
	config *hasura.AiAutoEmbeddingsConfigurationFragment,
	logger *slog.Logger,
) error {
	fnName := "ai_search_" + config.GetName()
	if err := ai.removeFunctionality(
		ctx, fnName, config.GetSchemaName(), logger,
	); err != nil {
		return fmt.Errorf("failed to remove search functionality: %w", err)
	}

	return nil
}

// sqlString escapes s for use inside a single-quoted SQL string literal.
func sqlString(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

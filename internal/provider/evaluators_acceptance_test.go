package provider

import (
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// TestAccLangfuseEvaluators exercises langfuse_evaluator and
// langfuse_evaluation_rule against a real Langfuse instance using the
// project keys seeded by testdata/docker-compose.yml. Unlike the organization
// workflow, this test does not need an enterprise license.
func TestAccLangfuseEvaluators(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("TF_ACC not set - skipping acceptance test")
	}

	testAccEvaluatorsPreCheck(t)

	suffix := rand.Intn(1000000)
	judgeName := fmt.Sprintf("acc-judge-%d", suffix)
	codeName := fmt.Sprintf("acc-code-%d", suffix)
	ruleName := fmt.Sprintf("acc-rule-%d", suffix)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLangfuseResourcesDestroyed,
		Steps: []resource.TestStep{
			// Step 1: create both evaluator types and a disabled draft rule with filters.
			{
				Config: testAccEvaluatorsConfig(judgeName, codeName, ruleName, "Rate {{input}} against {{output}} from 0 to 1.", false, "0.25"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("langfuse_evaluator.judge", "id"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "name", judgeName),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "type", "llm_as_judge"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "version", "1"),
					resource.TestCheckResourceAttrSet("langfuse_evaluator.judge", "version_id"),
					resource.TestCheckResourceAttrSet("langfuse_evaluator.judge", "status"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "prompt.#", "2"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "prompt.0.role", "system"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "variables.#", "2"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "variable_mapping.#", "2"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "output_definition.data_type", "NUMERIC"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "output_definition.min_value", "0"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "output_definition.max_value", "1"),
					resource.TestCheckNoResourceAttr("langfuse_evaluator.judge", "model_config"),
					resource.TestCheckNoResourceAttr("langfuse_evaluator.judge", "source_code"),

					resource.TestCheckResourceAttrSet("langfuse_evaluator.code", "id"),
					resource.TestCheckResourceAttr("langfuse_evaluator.code", "type", "code"),
					resource.TestCheckResourceAttr("langfuse_evaluator.code", "source_code_language", "TYPESCRIPT"),
					resource.TestCheckResourceAttr("langfuse_evaluator.code", "version", "1"),
					resource.TestCheckNoResourceAttr("langfuse_evaluator.code", "prompt"),

					resource.TestCheckResourceAttrSet("langfuse_evaluation_rule.rule", "id"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "name", ruleName),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "enabled", "false"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "sampling", "0.25"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "filter.#", "3"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "filter.0.values.#", "1"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "filter.1.value", "acceptance-user"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "filter.2.key", "tenant"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "evaluator_assignments.#", "2"),
					resource.TestCheckTypeSetElemAttrPair("langfuse_evaluation_rule.rule", "evaluator_assignments.*.evaluator_id", "langfuse_evaluator.judge", "id"),
					resource.TestCheckTypeSetElemAttrPair("langfuse_evaluation_rule.rule", "evaluator_assignments.*.evaluator_id", "langfuse_evaluator.code", "id"),
					testAccCheckAssignmentMappingCount("langfuse_evaluation_rule.rule", "langfuse_evaluator.judge", 2),
					testAccCheckAssignmentMappingCount("langfuse_evaluation_rule.rule", "langfuse_evaluator.code", 0),
				),
			},
			// Step 2: re-apply the same config; there must be no drift.
			{
				Config: testAccEvaluatorsConfig(judgeName, codeName, ruleName, "Rate {{input}} against {{output}} from 0 to 1.", false, "0.25"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// Step 3: change the prompt (new evaluator version, same id), enable the rule and change sampling.
			{
				Config: testAccEvaluatorsConfig(judgeName, codeName, ruleName, "Judge {{input}} versus {{output}}. Return a value between 0 and 1.", true, "1"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("langfuse_evaluator.judge", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("langfuse_evaluator.code", plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction("langfuse_evaluation_rule.rule", plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue("langfuse_evaluator.judge", tfjsonpath.New("id"), knownvalue.NotNull()),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "version", "2"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "prompt.1.content", "Judge {{input}} versus {{output}}. Return a value between 0 and 1."),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "enabled", "true"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.rule", "sampling", "1"),
				),
			},
			// Step 4: rename the evaluator only; metadata updates must not create a version.
			{
				Config: testAccEvaluatorsConfig(judgeName+"-renamed", codeName, ruleName, "Judge {{input}} versus {{output}}. Return a value between 0 and 1.", true, "1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "name", judgeName+"-renamed"),
					resource.TestCheckResourceAttr("langfuse_evaluator.judge", "version", "2"),
				),
			},
			// Step 5: import both resources.
			{
				ResourceName:      "langfuse_evaluator.judge",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccProjectScopedImportID("langfuse_evaluator.judge"),
			},
			{
				ResourceName:      "langfuse_evaluator.code",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccProjectScopedImportID("langfuse_evaluator.code"),
			},
			{
				ResourceName:      "langfuse_evaluation_rule.rule",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccProjectScopedImportID("langfuse_evaluation_rule.rule"),
			},
		},
	})
}

// TestAccLangfuseEvaluatorTypeChangeReplaces verifies that changing an
// evaluator's type destroys and recreates it.
func TestAccLangfuseEvaluatorTypeChangeReplaces(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("TF_ACC not set - skipping acceptance test")
	}

	testAccEvaluatorsPreCheck(t)

	name := fmt.Sprintf("acc-replace-%d", rand.Intn(1000000))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLangfuseResourcesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: testAccCodeEvaluatorConfig(name, "TYPESCRIPT"),
				Check:  resource.TestCheckResourceAttr("langfuse_evaluator.single", "source_code_language", "TYPESCRIPT"),
			},
			{
				Config: testAccJudgeOnlyConfig(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("langfuse_evaluator.single", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("langfuse_evaluator.single", "type", "llm_as_judge"),
			},
		},
	})
}

// Removing model_config must switch the evaluator back to the project default
// model. The API only does that for an explicit "modelConfig": null.
func TestAccLangfuseEvaluatorModelConfigRemoval(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("TF_ACC not set - skipping acceptance test")
	}

	testAccEvaluatorsPreCheck(t)

	name := fmt.Sprintf("acc-model-%d", rand.Intn(1000000))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLangfuseResourcesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: testAccJudgeWithModelConfig(name, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("langfuse_evaluator.single", "model_config.provider", "openai"),
					resource.TestCheckResourceAttr("langfuse_evaluator.single", "model_config.model", "gpt-4.1-mini"),
				),
			},
			{
				Config: testAccJudgeWithModelConfig(name, false),
				Check:  resource.TestCheckNoResourceAttr("langfuse_evaluator.single", "model_config.provider"),
			},
		},
	})
}

// The API keeps the experiment marker filter (isExperimentItemRootSpan = true)
// as the last filter. A config in that shape must apply without a diff, and
// any other placement must be rejected before it reaches the API.
func TestAccLangfuseEvaluationRuleExperimentFilter(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("TF_ACC not set - skipping acceptance test")
	}

	testAccEvaluatorsPreCheck(t)

	name := fmt.Sprintf("acc-experiment-%d", rand.Intn(1000000))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLangfuseResourcesDestroyed,
		Steps: []resource.TestStep{
			{
				Config:      testAccExperimentRuleConfig(name, false),
				ExpectError: regexp.MustCompile(`must be the last entry`),
			},
			{
				Config: testAccExperimentRuleConfig(name, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.experiment", "filter.#", "2"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.experiment", "filter.1.column", "isExperimentItemRootSpan"),
				),
			},
		},
	})
}

func testAccExperimentRuleConfig(name string, markerLast bool) string {
	marker := `{ type = "boolean", column = "isExperimentItemRootSpan", operator = "=", value = "true" },`
	user := `{ type = "string", column = "userId", operator = "=", value = "acceptance-user" },`
	first, second := marker, user
	if markerLast {
		first, second = user, marker
	}
	return testAccEvaluatorsProviderBlock() + fmt.Sprintf(`
resource "langfuse_evaluation_rule" "experiment" {
  project_public_key = local.project_public_key
  project_secret_key = local.project_secret_key

  name    = "%s"
  enabled = false

  filter = [
    %s
    %s
  ]
}
`, name, first, second)
}

// Changing type recreates the evaluator. With create_before_destroy the rule
// that references it moves to the new evaluator before the old one is deleted,
// so the rule stays enabled throughout. The plan check pins the order: without
// the lifecycle block the apply still succeeds, but the old evaluator is
// deleted first.
func TestAccLangfuseEvaluatorTypeChangeCreateBeforeDestroy(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("TF_ACC not set - skipping acceptance test")
	}

	testAccEvaluatorsPreCheck(t)

	name := fmt.Sprintf("acc-cbd-%d", rand.Intn(1000000))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckLangfuseResourcesDestroyed,
		Steps: []resource.TestStep{
			{
				Config: testAccCreateBeforeDestroyConfig(name, false),
				Check:  resource.TestCheckResourceAttr("langfuse_evaluation_rule.uses_swapped", "enabled", "true"),
			},
			{
				Config: testAccCreateBeforeDestroyConfig(name, true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("langfuse_evaluator.swapped", plancheck.ResourceActionCreateBeforeDestroy),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("langfuse_evaluator.swapped", "type", "llm_as_judge"),
					resource.TestCheckResourceAttr("langfuse_evaluation_rule.uses_swapped", "enabled", "true"),
					resource.TestCheckTypeSetElemAttrPair("langfuse_evaluation_rule.uses_swapped", "evaluator_assignments.*.evaluator_id", "langfuse_evaluator.swapped", "id"),
				),
			},
		},
	})
}

func testAccCreateBeforeDestroyConfig(name string, judge bool) string {
	definition := `
  type                 = "code"
  source_code_language = "TYPESCRIPT"
  source_code          = "function evaluate(ctx: EvaluationContext): EvaluationResult {\n  return { scores: [{ name: \"always_pass\", value: true, dataType: \"BOOLEAN\" }] };\n}\n"
`
	if judge {
		definition = `
  type = "llm_as_judge"

  prompt = [
    { role = "user", content = "Is {{output}} polite? Answer true or false." },
  ]

  variable_mapping = [
    { variable = "output", source = "output" },
  ]

  output_definition = {
    data_type = "BOOLEAN"
  }
`
	}
	return testAccEvaluatorsProviderBlock() + fmt.Sprintf(`
resource "langfuse_evaluator" "swapped" {
  project_public_key = local.project_public_key
  project_secret_key = local.project_secret_key
  name               = "%s"
%s
  lifecycle {
    create_before_destroy = true
  }
}

resource "langfuse_evaluation_rule" "uses_swapped" {
  project_public_key = local.project_public_key
  project_secret_key = local.project_secret_key

  name    = "%s-rule"
  enabled = true

  evaluator_assignments = [
    { evaluator_id = langfuse_evaluator.swapped.id },
  ]
}
`, name, definition, name)
}

func testAccEvaluatorsPreCheck(t *testing.T) {
	t.Helper()
	if v := os.Getenv("LANGFUSE_HOST"); v == "" {
		t.Fatal("LANGFUSE_HOST must be set for acceptance tests")
	}
	if os.Getenv("LANGFUSE_PROJECT_PUBLIC_KEY") == "" || os.Getenv("LANGFUSE_PROJECT_SECRET_KEY") == "" {
		t.Skip("LANGFUSE_PROJECT_PUBLIC_KEY and LANGFUSE_PROJECT_SECRET_KEY must be set - skipping evaluator acceptance tests")
	}
}

// testAccProjectScopedImportID builds <project_public_key>:<project_secret_key>:<id>
// from the state of the given resource.
// testAccCheckAssignmentMappingCount checks how many variable_mapping entries
// the rule stores for one evaluator. Assignments are a set, so the entry is
// looked up by evaluator ID instead of by position. A count of 0 means the
// mapping must be absent (null, inherited from the evaluator), not empty.
func testAccCheckAssignmentMappingCount(ruleName, evaluatorName string, want int) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rule, ok := s.RootModule().Resources[ruleName]
		if !ok {
			return fmt.Errorf("resource %s not found", ruleName)
		}
		evaluator, ok := s.RootModule().Resources[evaluatorName]
		if !ok {
			return fmt.Errorf("resource %s not found", evaluatorName)
		}

		const prefix, suffix = "evaluator_assignments.", ".evaluator_id"
		for key, value := range rule.Primary.Attributes {
			if !strings.HasPrefix(key, prefix) || !strings.HasSuffix(key, suffix) || value != evaluator.Primary.ID {
				continue
			}
			countKey := strings.TrimSuffix(key, suffix) + ".variable_mapping.#"
			got, found := rule.Primary.Attributes[countKey]
			if want == 0 {
				// An omitted mapping is null and has no count at all; an
				// explicit empty list would store a count of 0.
				if found {
					return fmt.Errorf("%s: assignment for %s must not store a variable_mapping, got %s entries", ruleName, evaluatorName, got)
				}
				return nil
			}
			if got != fmt.Sprint(want) {
				return fmt.Errorf("%s: assignment for %s has %q variable_mapping entries, want %d", ruleName, evaluatorName, got, want)
			}
			return nil
		}
		return fmt.Errorf("%s: no assignment for %s", ruleName, evaluatorName)
	}
}

func testAccProjectScopedImportID(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", resourceName)
		}
		return fmt.Sprintf("%s:%s:%s",
			rs.Primary.Attributes["project_public_key"],
			rs.Primary.Attributes["project_secret_key"],
			rs.Primary.ID,
		), nil
	}
}

func testAccEvaluatorsProviderBlock() string {
	return fmt.Sprintf(`
provider "langfuse" {
  host          = "%s"
  admin_api_key = "%s"
}

locals {
  project_public_key = "%s"
  project_secret_key = "%s"
}
`,
		os.Getenv("LANGFUSE_HOST"),
		os.Getenv("LANGFUSE_ADMIN_KEY"),
		os.Getenv("LANGFUSE_PROJECT_PUBLIC_KEY"),
		os.Getenv("LANGFUSE_PROJECT_SECRET_KEY"),
	)
}

func testAccEvaluatorsConfig(judgeName, codeName, ruleName, userPrompt string, enabled bool, sampling string) string {
	return testAccEvaluatorsProviderBlock() + fmt.Sprintf(`
resource "langfuse_evaluator" "judge" {
  project_public_key = local.project_public_key
  project_secret_key = local.project_secret_key

  name        = "%s"
  description = "Acceptance test judge"
  type        = "llm_as_judge"

  prompt = [
    { role = "system", content = "You are a strict evaluator." },
    { role = "user", content = "%s" },
  ]

  variable_mapping = [
    { variable = "input", source = "input" },
    { variable = "output", source = "output" },
  ]

  output_definition = {
    data_type                    = "NUMERIC"
    min_value                    = 0
    max_value                    = 1
    score_reasoning_instructions = "One sentence."
  }
}

resource "langfuse_evaluator" "code" {
  project_public_key = local.project_public_key
  project_secret_key = local.project_secret_key

  name                 = "%s"
  type                 = "code"
  source_code_language = "TYPESCRIPT"
  source_code          = "function evaluate({ observation: { output } }: EvaluationContext): EvaluationResult {\n  return { scores: [{ name: \"answer_length_ok\", value: String(output ?? \"\").length < 500, dataType: \"BOOLEAN\" }] };\n}\n"
}

resource "langfuse_evaluation_rule" "rule" {
  project_public_key = local.project_public_key
  project_secret_key = local.project_secret_key

  name     = "%s"
  enabled  = %t
  sampling = %s

  filter = [
    { type = "stringOptions", column = "type", operator = "any of", values = ["GENERATION"] },
    { type = "string", column = "userId", operator = "=", value = "acceptance-user" },
    { type = "stringObject", column = "metadata", key = "tenant", operator = "=", value = "acme" },
  ]

  evaluator_assignments = [
    {
      evaluator_id = langfuse_evaluator.judge.id
      variable_mapping = [
        { variable = "input", source = "input" },
        { variable = "output", source = "metadata", json_path = "$.answer" },
      ]
    },
    {
      evaluator_id = langfuse_evaluator.code.id
    },
  ]
}
`, judgeName, userPrompt, codeName, ruleName, enabled, sampling)
}

func testAccCodeEvaluatorConfig(name, language string) string {
	return testAccEvaluatorsProviderBlock() + fmt.Sprintf(`
resource "langfuse_evaluator" "single" {
  project_public_key   = local.project_public_key
  project_secret_key   = local.project_secret_key
  name                 = "%s"
  type                 = "code"
  source_code_language = "%s"
  source_code          = "function evaluate(ctx: EvaluationContext): EvaluationResult {\n  return { scores: [{ name: \"always_pass\", value: true, dataType: \"BOOLEAN\" }] };\n}\n"
}
`, name, language)
}

func testAccJudgeOnlyConfig(name string) string {
	return testAccJudgeWithModelConfig(name, false)
}

func testAccJudgeWithModelConfig(name string, withModelConfig bool) string {
	modelConfig := ""
	if withModelConfig {
		modelConfig = `
  model_config = {
    provider = "openai"
    model    = "gpt-4.1-mini"
  }
`
	}
	return testAccEvaluatorsProviderBlock() + fmt.Sprintf(`
resource "langfuse_evaluator" "single" {
  project_public_key = local.project_public_key
  project_secret_key = local.project_secret_key
  name               = "%s"
  type               = "llm_as_judge"

  prompt = [
    { role = "user", content = "Is {{output}} polite? Answer true or false." },
  ]
%s
  output_definition = {
    data_type = "BOOLEAN"
  }
}
`, name, modelConfig)
}

import { ToolImpl } from ".";
import { TntError, TntErrorReason } from "../../util/errors";
import { getStringArg } from "../parseArgs";
import { formatToolError } from "../toolOutput";

export const requestRuleImpl: ToolImpl = async (args, extras) => {
  const name = getStringArg(args, "name");

  // Find the rule by name in the config
  const rule = extras.config.rules.find((r) => r.name === name);

  if (!rule || !rule.sourceFile) {
    throw new TntError(
      TntErrorReason.RuleNotFound,
      formatToolError({
        what: `Rule with name "${name}" not found or has no file path`,
        why: "no configured rule carries that name",
        nextStep:
          "check the rule names in the rules configuration and pass one of them as name",
      }),
    );
  }

  return [
    {
      name: rule.name ?? "",
      description: rule.description ?? "",
      content: rule.rule,
      uri: {
        type: "file",
        value: rule.sourceFile,
      },
    },
  ];
};

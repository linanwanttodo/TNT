import { t } from "core/i18n/index.js";
import { Box, Text } from "ink";
import React from "react";

import {
  ApiClientServiceState,
  ConfigServiceState,
  MCPServiceState,
  ModelServiceState,
} from "../services/types.js";

import { themedBoxStyles } from "./styles.js";
import { symbols } from "./symbols.js";
import { useTheme } from "./theme/tokens.js";

interface ServiceDebuggerProps {
  services: {
    config?: ConfigServiceState;
    model?: ModelServiceState;
    mcp?: MCPServiceState;
    apiClient?: ApiClientServiceState;
  };
  loading: boolean;
  error: any;
  allReady: boolean;
  servicesLoading: boolean;
  servicesError: any;
}

const ServiceDebugger: React.FC<ServiceDebuggerProps> = ({
  services,
  loading,
  error,
  allReady,
  servicesLoading,
  servicesError,
}) => {
  const theme = useTheme();
  const getServiceStatus = (serviceName: string, service: any) => {
    if (!service) return t("debug.notLoaded");
    if (service.error) return t("debug.serviceError", { error: service.error });
    return t("debug.ready", { mark: symbols().check });
  };

  const getServiceDetails = (serviceName: string, service: any) => {
    switch (serviceName) {
      case "config":
        return service?.config
          ? `Config: ${service.config.name}`
          : t("debug.noConfig");
      case "model":
        return service?.model
          ? t("debug.modelLabel", { name: service.model.name })
          : t("debug.noModel");
      case "mcp":
        return service?.mcpService
          ? t("debug.toolsLabel", {
              count: service.mcpService.getTools()?.length || 0,
            })
          : t("debug.noMcp");
      case "apiClient":
        return service?.apiClient ? t("debug.apiReady") : t("debug.noApi");
      default:
        return "";
    }
  };

  return (
    <Box {...themedBoxStyles(theme)}>
      <Text bold color={theme.accent}>
        {t("debug.title")}
      </Text>
      <Text> </Text>

      <Text color={theme.status.warning}>{t("debug.overallStatus")}</Text>
      <Text>
        {t("debug.loading", {
          value: loading ? "~ Yes" : `${symbols().check} No`,
        })}
      </Text>
      <Text>
        {t("debug.allReady", {
          value: allReady ? `${symbols().check} Yes` : "x No",
        })}
      </Text>
      <Text>
        {t("debug.servicesLoading", {
          value: servicesLoading ? "~ Yes" : `${symbols().check} No`,
        })}
      </Text>

      {error && (
        <Text color={theme.status.error}>
          {t("debug.error", { error: String(error) })}
        </Text>
      )}

      {servicesError && (
        <Text color={theme.status.error}>
          {t("debug.servicesError", { error: String(servicesError) })}
        </Text>
      )}

      <Text> </Text>
      <Text color={theme.status.warning}>{t("debug.individualServices")}</Text>

      {["config", "model", "mcp", "apiClient"].map((serviceName) => {
        const service = services[serviceName as keyof typeof services];
        const status = getServiceStatus(serviceName, service);
        const details = getServiceDetails(serviceName, service);

        return (
          <Box key={serviceName} flexDirection="column" marginLeft={2}>
            <Text>
              <Text color={theme.text.primary}>{serviceName}:</Text> {status}
            </Text>
            {details && (
              <Box marginLeft={2}>
                <Text color={theme.text.secondary}>{details}</Text>
              </Box>
            )}
          </Box>
        );
      })}

      <Text> </Text>
      <Text color={theme.status.warning}>{t("debug.introConditions")}</Text>
      <Text>
        {t("debug.servicesReady", {
          mark: allReady ? symbols().check : "x",
        })}
      </Text>
      <Text>
        {t("debug.hasConfig", {
          mark: services.config?.config ? symbols().check : "x",
        })}
      </Text>
      <Text>
        {t("debug.hasModel", {
          mark: services.model?.model ? symbols().check : "x",
        })}
      </Text>
      <Text>
        {t("debug.hasMcp", {
          mark: services.mcp?.mcpService ? symbols().check : "x",
        })}
      </Text>

      <Text> </Text>
      <Text color="gray" italic>
        {t("debug.commentOut")}
      </Text>
    </Box>
  );
};

export { ServiceDebugger };

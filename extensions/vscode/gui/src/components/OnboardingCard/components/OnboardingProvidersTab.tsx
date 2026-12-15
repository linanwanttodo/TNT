import { OnboardingModes } from "core/protocol/core";
import { FormProvider, useForm } from "react-hook-form";
import { AddModelForm } from "../../../forms/AddModelForm";
import { providers } from "../../../pages/AddNewModel/configs/providers";
import { useAppDispatch } from "../../../redux/hooks";
import { setDialogMessage, setShowDialog } from "../../../redux/slices/uiSlice";
import { useSubmitOnboarding } from "../hooks/useSubmitOnboarding";

interface OnboardingProvidersTabProps {
  /** Whether this is being shown in a dialog context */
  isDialog?: boolean;
}

export function OnboardingProvidersTab({
  isDialog,
}: OnboardingProvidersTabProps) {
  const formMethods = useForm();
  const dispatch = useAppDispatch();
  const { submitOnboarding } = useSubmitOnboarding(
    OnboardingModes.API_KEY,
    isDialog,
  );

  const providerConfigs = [
    providers["openai"],
    providers["anthropic"],
    providers["gemini"],
  ];

  const handleFormSubmit = () => {
    for (const config of providerConfigs) {
      const apiKey = formMethods.watch(`${config?.provider}_apiKey`);
      if (apiKey?.trim()) {
        submitOnboarding(config?.provider, apiKey);
        return;
      }
    }
  };

  const handleClickMoreProviders = () => {
    dispatch(setShowDialog(true));
    dispatch(
      setDialogMessage(
        <AddModelForm
          onDone={() => {
            dispatch(setShowDialog(false));
            submitOnboarding();
          }}
        />,
      ),
    );
  };

  const hasAnyApiKey = providerConfigs.some((config) => {
    const apiKey = formMethods.watch(`${config?.provider}_apiKey`);
    return apiKey?.trim();
  });

  return (
    <div className="w-full">
      <FormProvider {...formMethods}>
        <div className="mt-5 space-y-5">
          <div className="space-y-4">
            {providerConfigs.map((config) => (
              <div key={config?.provider} className="space-y-1.5">
                <label className="text-foreground flex items-center gap-2 text-xs font-medium">
                  {window.vscMediaUrl && (
                    <img
                      src={`${window.vscMediaUrl}/logos/${config?.icon}`}
                      alt={config?.provider}
                      className="h-4 w-4 object-contain"
                    />
                  )}
                  {config?.title}
                </label>
                <input
                  id={`${config?.provider}_apiKey`}
                  type="password"
                  placeholder={`Enter your ${config?.title} API key`}
                  className="text-foreground placeholder:text-description-muted h-8 w-full rounded-[var(--tnt-radius-base)] border border-solid border-[color:var(--tnt-stroke-secondary)] bg-[color:var(--tnt-bg-quinary)] px-2.5 text-xs focus:border-[color:var(--tnt-stroke-primary)] focus:outline-none"
                  {...formMethods.register(`${config?.provider}_apiKey`)}
                />
                <p className="text-description-muted text-[11px]">
                  <a
                    href={config?.apiKeyUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-link hover:underline"
                  >
                    Create a key
                  </a>{" "}
                  in the {config?.title} console.
                </p>
              </div>
            ))}
          </div>

          <button
            type="button"
            onClick={handleFormSubmit}
            disabled={!hasAnyApiKey}
            className="h-8 w-full rounded-[var(--tnt-radius-base)] border-none bg-[color:var(--tnt-accent)] text-xs font-medium text-[color:var(--tnt-accent-foreground)] transition-colors hover:bg-[color:var(--vscode-button-hoverBackground,var(--tnt-accent))] disabled:cursor-not-allowed disabled:opacity-50"
          >
            Connect
          </button>

          <button
            type="button"
            onClick={handleClickMoreProviders}
            className="text-description hover:text-foreground h-8 w-full rounded-[var(--tnt-radius-base)] text-xs transition-colors hover:bg-[color:var(--tnt-bg-quaternary)]"
          >
            Browse all providers
          </button>
        </div>
      </FormProvider>
    </div>
  );
}

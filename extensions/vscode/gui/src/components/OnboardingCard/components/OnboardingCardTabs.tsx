import { KeyIcon } from "@heroicons/react/24/outline";
import { OnboardingModes } from "core/protocol/core";
import OllamaLogo from "../../svg/OllamaLogo";

interface OnboardingCardTabsProps {
  activeTab: OnboardingModes;
  onTabClick: (tabName: OnboardingModes) => void;
}

function renderIcon(tabTitle: OnboardingModes) {
  if (tabTitle === OnboardingModes.API_KEY) {
    return <KeyIcon className="h-3.5 w-3.5" />;
  }
  return <OllamaLogo width={14} height={14} />;
}

export function OnboardingCardTabs({
  activeTab,
  onTabClick,
}: OnboardingCardTabsProps) {
  const tabs = [OnboardingModes.API_KEY, OnboardingModes.LOCAL];

  return (
    <div className="mt-3 inline-flex rounded-[var(--tnt-radius-lg)] border border-[color:var(--tnt-stroke-tertiary)] bg-[color:var(--tnt-bg-quinary)] p-0.5">
      {tabs.map((tabTitle) => {
        const isActive = activeTab === tabTitle;
        return (
          <button
            key={tabTitle}
            type="button"
            className={`flex h-7 items-center gap-1.5 rounded-[var(--tnt-radius-base)] px-2.5 text-xs transition-colors ${
              isActive
                ? "text-foreground bg-[color:var(--tnt-bg-quaternary)]"
                : "text-description hover:text-foreground hover:bg-[color:var(--tnt-bg-quinary)]"
            }`}
            onClick={() => onTabClick(tabTitle)}
            data-testid={`onboarding-tab-${tabTitle}`}
          >
            {renderIcon(tabTitle)}
            {tabTitle}
          </button>
        );
      })}
    </div>
  );
}

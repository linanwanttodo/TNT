import { OnboardingCard } from "../../components/OnboardingCard";

export interface EmptyChatBodyProps {
  showOnboardingCard?: boolean;
}

export function EmptyChatBody({ showOnboardingCard }: EmptyChatBodyProps) {
  if (!showOnboardingCard) {
    return null;
  }

  return (
    <div className="agent-welcome">
      <div className="agent-welcome-inner">
        <OnboardingCard />
      </div>
    </div>
  );
}

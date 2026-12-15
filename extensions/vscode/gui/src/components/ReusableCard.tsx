import { XMarkIcon } from "@heroicons/react/24/outline";
import styled from "styled-components";
import { CloseButton } from ".";

const StyledCard = styled.div`
  margin: auto;
  border-radius: var(--tnt-radius-xl);
  background-color: var(--tnt-bg-elevated);
  border: 1px solid var(--tnt-stroke-secondary);
`;

interface ReusableCardProps {
  children: React.ReactNode;
  showCloseButton?: boolean;
  onClose?: () => void;
  className?: string;
  testId?: string;
}

export function ReusableCard({
  children,
  showCloseButton,
  onClose,
  className = "",
  testId,
}: ReusableCardProps) {
  return (
    <StyledCard
      className={`xs:px-4 relative px-3 py-4 ${className}`}
      data-testid={testId}
    >
      {showCloseButton && (
        <CloseButton onClick={onClose}>
          <XMarkIcon className="flex h-5 w-5 hover:brightness-125" />
        </CloseButton>
      )}
      <div className="content">{children}</div>
    </StyledCard>
  );
}

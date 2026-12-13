import styled from "styled-components";

const HoverItem = styled.span<{ isActive?: boolean; px?: number }>`
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 22px;
  padding: 0 ${(props) => props.px ?? 4}px;
  cursor: pointer;
  border-radius: var(--tnt-radius-base);
  transition:
    color 150ms,
    background-color 150ms;

  &:hover {
    background-color: var(--tnt-bg-quaternary);
    color: var(--tnt-text-primary);
  }
`;

export default HoverItem;

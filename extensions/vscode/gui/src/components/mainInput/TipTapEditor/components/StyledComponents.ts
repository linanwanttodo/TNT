import styled from "styled-components";
import { vscBadgeBackground, vscForeground } from "../../..";

export const InputBoxDiv = styled.div<{}>`
  resize: none;
  font-family: inherit;
  margin: 0;
  height: auto;
  color: ${vscForeground};
  outline: none;
  font-size: var(--tnt-font-size-input);
  line-height: 24px;

  &::placeholder {
    color: var(--tnt-text-quaternary);
  }

  display: flex;
  flex-direction: column;
`;

export const HoverDiv = styled.div`
  position: absolute;
  width: 100%;
  height: 100%;
  top: 0;
  left: 0;
  opacity: 0.5;
  background-color: ${vscBadgeBackground};
  color: ${vscForeground};
  display: flex;
  align-items: center;
  justify-content: center;
`;

export const HoverTextDiv = styled.div`
  position: absolute;
  width: 100%;
  height: 100%;
  top: 0;
  left: 0;
  color: ${vscForeground};
  display: flex;
  align-items: center;
  justify-content: center;
`;

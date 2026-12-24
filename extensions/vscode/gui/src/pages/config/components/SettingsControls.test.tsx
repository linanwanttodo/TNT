import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import userEvent from "@testing-library/user-event";
import { expect, test, vi } from "vitest";
import {
  SettingsField,
  SettingsSelect,
  SettingsSwitch,
} from "./SettingsControls";

test("switch exposes role=switch, aria-checked and toggles by click", () => {
  const onChange = vi.fn();
  const { rerender } = render(
    <SettingsSwitch
      checked={false}
      label="Enable feature"
      onChange={onChange}
    />,
  );
  const toggle = screen.getByRole("switch", { name: "Enable feature" });
  expect(toggle.getAttribute("aria-checked")).toBe("false");
  expect(toggle.getAttribute("data-on")).toBe("false");

  fireEvent.click(toggle);
  expect(onChange).toHaveBeenCalledWith(true);

  rerender(
    <SettingsSwitch checked label="Enable feature" onChange={onChange} />,
  );
  expect(toggle.getAttribute("aria-checked")).toBe("true");
  expect(toggle.getAttribute("data-on")).toBe("true");
});

test("switch is keyboard reachable and activates with Space", async () => {
  const onChange = vi.fn();
  const user = userEvent.setup();
  render(
    <SettingsSwitch
      checked={false}
      label="Enable feature"
      onChange={onChange}
    />,
  );
  await user.tab();
  const toggle = screen.getByRole("switch", { name: "Enable feature" });
  expect(toggle).toHaveFocus();
  await user.keyboard(" ");
  expect(onChange).toHaveBeenCalledWith(true);
});

function ControlledSelect({ onChange }: { onChange: (value: string) => void }) {
  const [value, setValue] = useState("user");
  return (
    <SettingsSelect
      label="Write layer"
      value={value}
      onChange={(event) => {
        setValue(event.target.value);
        onChange(event.target.value);
      }}
    >
      <option value="user">User</option>
      <option value="project">Project</option>
      <option value="local">Local</option>
    </SettingsSelect>
  );
}

test("select keeps native semantics with a label and reports changes", () => {
  const onChange = vi.fn();
  render(<ControlledSelect onChange={onChange} />);
  const select = screen.getByLabelText("Write layer") as HTMLSelectElement;
  expect(select.tagName).toBe("SELECT");
  expect(select.value).toBe("user");
  fireEvent.change(select, { target: { value: "project" } });
  expect(onChange).toHaveBeenCalledWith("project");
  expect(select.value).toBe("project");
});

test("required field marks the star as decorative", () => {
  render(
    <SettingsField label="Model name" htmlFor="name" required>
      <input id="name" aria-label="Model name" />
    </SettingsField>,
  );
  expect(screen.getByLabelText("Model name")).toBeTruthy();
  expect(screen.getByText("*").getAttribute("aria-hidden")).toBe("true");
});

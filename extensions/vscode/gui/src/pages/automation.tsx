import { useContext, useEffect, useState } from "react";
import styled from "styled-components";
import { PageHeader } from "../components/PageHeader";
import { IdeMessengerContext } from "../context/IdeMessenger";
import { useNavigationListener } from "../hooks/useNavigationListener";

// Local automation (scheduled tasks). Tasks fire only while a host
// process is alive (this editor, or `tnt schedule daemon`); there is
// no cloud scheduler. The form states that plainly instead of
// implying always-on execution.

interface ScheduledTask {
  id: string;
  name: string;
  prompt: string;
  workspace: string;
  model?: string;
  permissionMode: string;
  enabled: boolean;
  cron?: string;
  intervalMinutes?: number;
  timeZone: string;
  missedPolicy: string;
  lastRunAt?: string;
  nextRunAt?: string;
}

interface RunRecord {
  taskId: string;
  taskName: string;
  startedAt: string;
  status: string;
  trigger: string;
  error?: string;
}

const Wrap = styled.div`
  padding: 12px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  overflow-y: auto;
`;
const Card = styled.div`
  border: 1px solid var(--vscode-panel-border, #4444);
  border-radius: 8px;
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
`;
const Row = styled.div`
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
`;
const Muted = styled.span`
  opacity: 0.7;
  font-size: 12px;
`;
const Input = styled.input`
  background: var(--vscode-input-background);
  color: var(--vscode-input-foreground);
  border: 1px solid var(--vscode-input-border, #4444);
  border-radius: 4px;
  padding: 5px 8px;
  flex: 1;
  min-width: 140px;
`;
const Textarea = styled.textarea`
  background: var(--vscode-input-background);
  color: var(--vscode-input-foreground);
  border: 1px solid var(--vscode-input-border, #4444);
  border-radius: 4px;
  padding: 5px 8px;
  min-height: 56px;
  width: 100%;
  box-sizing: border-box;
`;
const Select = styled.select`
  background: var(--vscode-dropdown-background);
  color: var(--vscode-dropdown-foreground);
  border: 1px solid var(--vscode-dropdown-border, #4444);
  border-radius: 4px;
  padding: 5px;
`;
const Button = styled.button`
  background: var(--vscode-button-background);
  color: var(--vscode-button-foreground);
  border: none;
  border-radius: 4px;
  padding: 5px 12px;
  cursor: pointer;
  &:hover {
    background: var(--vscode-button-hoverBackground);
  }
  &:disabled {
    opacity: 0.5;
    cursor: default;
  }
`;
const GhostButton = styled(Button)`
  background: transparent;
  color: inherit;
  border: 1px solid var(--vscode-panel-border, #4444);
`;

const emptyForm = {
  id: undefined as string | undefined,
  name: "",
  prompt: "",
  workspace: "",
  model: "",
  permissionMode: "auto",
  trigger: "cron" as "cron" | "interval",
  cron: "0 9 * * mon-fri",
  intervalMinutes: 60,
  missedPolicy: "skip",
  enabled: true,
};

function Automation() {
  useNavigationListener();
  const ideMessenger = useContext(IdeMessengerContext);
  const [tasks, setTasks] = useState<ScheduledTask[]>([]);
  const [history, setHistory] = useState<RunRecord[]>([]);
  const [form, setForm] = useState(emptyForm);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState<string>();

  const refresh = async () => {
    const [t, h] = await Promise.all([
      ideMessenger.request("scheduled/list", undefined),
      ideMessenger.request("scheduled/history", { limit: 50 }),
    ]);
    if (t.status === "success") setTasks(t.content as ScheduledTask[]);
    if (h.status === "success") setHistory(h.content as RunRecord[]);
  };

  useEffect(() => {
    void refresh();
    const timer = setInterval(() => void refresh(), 15000);
    return () => clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const save = async () => {
    setError(undefined);
    const result = await ideMessenger.request("scheduled/upsert", {
      id: form.id,
      name: form.name,
      prompt: form.prompt,
      workspace: form.workspace,
      model: form.model || undefined,
      permissionMode: form.permissionMode as never,
      cron: form.trigger === "cron" ? form.cron : undefined,
      intervalMinutes:
        form.trigger === "interval" ? Number(form.intervalMinutes) : undefined,
      missedPolicy: form.missedPolicy as never,
      enabled: form.enabled,
    });
    if (result.status === "error") {
      setError(result.error);
      return;
    }
    setForm(emptyForm);
    void refresh();
  };

  const act = async (label: string, fn: () => Promise<unknown>) => {
    setBusy(label);
    try {
      await fn();
    } finally {
      setBusy(undefined);
      void refresh();
    }
  };

  return (
    <div>
      <PageHeader title="Automation" />
      <Wrap>
        <Muted>
          Local scheduled tasks. They fire only while a host is running — this
          editor, or <code>tnt schedule daemon</code> in a terminal. Nothing
          runs in the cloud; if no host is alive at the scheduled time, the
          missed-run policy applies on next start. The prompt runs as your
          instruction with the chosen permission mode (default: auto).
        </Muted>

        {tasks.map((task) => (
          <Card key={task.id}>
            <Row>
              <strong>
                {task.enabled ? "●" : "○"} {task.name}
              </strong>
              <Muted>
                {task.cron
                  ? `cron "${task.cron}" (${task.timeZone})`
                  : `every ${task.intervalMinutes}m`}
                {" · "}mode {task.permissionMode}
                {task.model ? ` · ${task.model}` : ""}
                {" · "}missed: {task.missedPolicy}
              </Muted>
            </Row>
            <Muted>{task.prompt}</Muted>
            <Muted>
              {task.workspace} · next {task.nextRunAt ?? "-"} · last{" "}
              {task.lastRunAt ?? "-"}
            </Muted>
            <Row>
              <GhostButton
                disabled={busy === task.id}
                onClick={() =>
                  act(task.id, () =>
                    ideMessenger.request("scheduled/runNow", { id: task.id }),
                  )
                }
              >
                Run now
              </GhostButton>
              <GhostButton
                onClick={() =>
                  act(task.id, () =>
                    ideMessenger.request("scheduled/upsert", {
                      ...task,
                      enabled: !task.enabled,
                    } as never),
                  )
                }
              >
                {task.enabled ? "Disable" : "Enable"}
              </GhostButton>
              <GhostButton
                onClick={() =>
                  setForm({
                    id: task.id,
                    name: task.name,
                    prompt: task.prompt,
                    workspace: task.workspace,
                    model: task.model ?? "",
                    permissionMode: task.permissionMode,
                    trigger: task.cron ? "cron" : "interval",
                    cron: task.cron ?? "0 9 * * mon-fri",
                    intervalMinutes: task.intervalMinutes ?? 60,
                    missedPolicy: task.missedPolicy,
                    enabled: task.enabled,
                  })
                }
              >
                Edit
              </GhostButton>
              <GhostButton
                onClick={() =>
                  act(task.id, () =>
                    ideMessenger.request("scheduled/delete", { id: task.id }),
                  )
                }
              >
                Delete
              </GhostButton>
            </Row>
          </Card>
        ))}

        <Card>
          <strong>{form.id ? "Edit task" : "New task"}</strong>
          <Row>
            <Input
              placeholder="Name"
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
            />
            <Input
              placeholder="Workspace directory"
              value={form.workspace}
              onChange={(e) => setForm({ ...form, workspace: e.target.value })}
            />
            <Input
              placeholder="Model (optional)"
              value={form.model}
              onChange={(e) => setForm({ ...form, model: e.target.value })}
            />
          </Row>
          <Textarea
            placeholder="Prompt to run on schedule"
            value={form.prompt}
            onChange={(e) => setForm({ ...form, prompt: e.target.value })}
          />
          <Row>
            <Select
              value={form.trigger}
              onChange={(e) =>
                setForm({ ...form, trigger: e.target.value as never })
              }
            >
              <option value="cron">Cron</option>
              <option value="interval">Interval</option>
            </Select>
            {form.trigger === "cron" ? (
              <Input
                value={form.cron}
                onChange={(e) => setForm({ ...form, cron: e.target.value })}
              />
            ) : (
              <Input
                type="number"
                min={1}
                value={form.intervalMinutes}
                onChange={(e) =>
                  setForm({ ...form, intervalMinutes: Number(e.target.value) })
                }
              />
            )}
            <Select
              value={form.permissionMode}
              onChange={(e) =>
                setForm({ ...form, permissionMode: e.target.value })
              }
            >
              <option value="manual">manual</option>
              <option value="auto">auto</option>
              <option value="acceptEdits">acceptEdits</option>
              <option value="plan">plan</option>
              <option value="bypass">bypass (no approvals)</option>
            </Select>
            <Select
              value={form.missedPolicy}
              onChange={(e) =>
                setForm({ ...form, missedPolicy: e.target.value })
              }
            >
              <option value="skip">missed: skip</option>
              <option value="run-once">missed: run once</option>
            </Select>
            <Button onClick={() => void save()}>
              {form.id ? "Save" : "Create"}
            </Button>
            {form.id && (
              <GhostButton onClick={() => setForm(emptyForm)}>
                Cancel
              </GhostButton>
            )}
          </Row>
          {error && <Muted>⚠ {error}</Muted>}
        </Card>

        <strong>Run history</strong>
        {history.length === 0 && <Muted>No runs yet.</Muted>}
        {history.map((r, i) => (
          <Row key={`${r.startedAt}-${i}`}>
            <Muted>
              {r.startedAt} · {r.taskName} · {r.status} ({r.trigger})
              {r.error ? ` · ${r.error}` : ""}
            </Muted>
          </Row>
        ))}
      </Wrap>
    </div>
  );
}

export default Automation;

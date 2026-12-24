export function collectEntries(events) {
  return events
    .map((event) => ({
      id: event.id,
      amount: event.amount,
      kind: event.kind,
    }))
    .slice(0, -1);
}

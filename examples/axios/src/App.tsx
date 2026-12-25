import { useState } from "react";
import { UserRole } from "@examples/apis";
import { users } from "./client";

type DemoAction = {
  label: string;
  run: () => Promise<unknown>;
};

const actions: DemoAction[] = [
  {
    label: "ListUsers",
    run: () =>
      users.ListUsers({
        pageSize: 20,
        query: "ada",
        roles: [UserRole.USER_ROLE_ADMIN],
        activeOnly: true,
        labels: { team: "platform" },
      }),
  },
  {
    label: "GetUser",
    run: () => users.GetUser({ id: "u-1" }),
  },
  {
    label: "CreateUser",
    run: () =>
      users.CreateUser({
        user: {
          id: "u-2",
          displayName: "Grace Hopper",
          email: "grace@example.com",
          role: UserRole.USER_ROLE_MEMBER,
          active: true,
          labels: { team: "compiler" },
        },
      }),
  },
  {
    label: "UpdateUser",
    run: () =>
      users.UpdateUser({
        user: { id: "u-1", displayName: "Ada Lovelace (updated)" },
        updateMask: "displayName",
      }),
  },
];

export default function App() {
  const [output, setOutput] = useState("Pick a generated client method.");
  const [busy, setBusy] = useState(false);

  async function call(action: DemoAction): Promise<void> {
    setBusy(true);
    try {
      const result = await action.run();
      setOutput(`${action.label}\n\n${JSON.stringify(result, null, 2)}`);
    } catch (err) {
      setOutput(`${action.label}\n\n${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setBusy(false);
    }
  }

  return (
    <main>
      <h1>protoc-gen-grpc-gateway-typescript + axios</h1>
      <p className="lead">
        The generated <code>UserService</code> client calls the axios transport implemented in{" "}
        <code>src/transport.ts</code>. The mock API middleware in <code>mock-api.ts</code> answers
        the proto&apos;s <code>google.api.http</code> routes.
      </p>

      <div className="actions">
        {actions.map((action) => (
          <button
            key={action.label}
            type="button"
            disabled={busy}
            onClick={() => void call(action)}
          >
            {action.label}
          </button>
        ))}
      </div>

      <pre className="output">{output}</pre>
    </main>
  );
}

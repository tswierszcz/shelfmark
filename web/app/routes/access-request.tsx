import { Link, useSearchParams } from "react-router";
import { Logo } from "../components/logo";
import { BUTTON_VARIANT_CLASSES } from "../components/button";

export default function AccessRequest() {
  const [params] = useSearchParams();
  const denied = params.get("status") === "denied";
  return <main className="flex min-h-screen items-center justify-center p-4">
    <section className="w-full max-w-md space-y-4 rounded-lg border border-rule bg-bg-soft p-6">
      <Logo />
      <h1 className="font-serif text-xl font-semibold">{denied ? "Access is not approved" : "Access requested"}</h1>
      <p className="text-ink-dim">{denied ? "An administrator has declined or revoked access for this Google account. Contact the demo owner if you need help." : "Your Google account has been verified. An administrator must approve your request before you can open the demo."}</p>
      {!denied && <p className="text-sm text-ink-faint">Once your access is approved, sign in with Google again.</p>}
      <Link to="/login" className={`${BUTTON_VARIANT_CLASSES.secondary} inline-block`}>Back to sign in</Link>
    </section>
  </main>;
}

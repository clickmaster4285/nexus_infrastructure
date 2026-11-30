import { Suspense } from "react";
import type { Metadata } from "next";
import { LoginView } from "@/components/login/login-view";

export const metadata: Metadata = {
  title: "Sign in",
};

export default function LoginPage() {
  return (
    <Suspense fallback={<div className="min-h-svh bg-background" />}>
      <LoginView />
    </Suspense>
  );
}

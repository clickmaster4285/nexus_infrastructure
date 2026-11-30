"use client";

import { useEffect, useRef, useState, type FormEvent } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { ArrowRight, Eye, EyeOff, LoaderCircle, LockKeyhole, Mail, UserRound } from "lucide-react";
import { useLogin } from "@/hooks/useAuth";
import { getApiErrorMessage } from "@/lib/api";
import { cn } from "@/lib/utils";

const focus =
  "focus-visible:outline focus-visible:outline-[0.1875rem] focus-visible:outline-offset-2 focus-visible:outline-[rgb(21_101_232/0.3)]";

const inputClass =
  "h-11 min-w-0 flex-1 border-0 bg-transparent text-[0.875rem] text-[oklch(0.3308_0.0843_257.71)] outline-0 [caret-color:oklch(0.3308_0.0843_257.71)] [color-scheme:light] placeholder:text-[oklch(0.7591_0.0327_257.25)] [&:-webkit-autofill]:[-webkit-box-shadow:0_0_0_1000px_rgb(255_255_255/0.82)_inset] [&:-webkit-autofill]:[-webkit-text-fill-color:oklch(0.3308_0.0843_257.71)] [&:-webkit-autofill]:[caret-color:oklch(0.3308_0.0843_257.71)] [&:-webkit-autofill]:[transition:background-color_9999s_ease-in-out_0s]";

function inputShell(hasError: boolean) {
  return cn(
    "flex min-h-[2.875rem] items-center gap-[0.6875rem] rounded-[0.6875rem] border px-3.5 bg-card/85 transition-[border-color,box-shadow,background] duration-150 focus-within:bg-card focus-within:ring-2 focus-within:ring-ring/30",
    hasError ? "border-destructive focus-within:ring-destructive/30" : "border-input focus-within:border-primary",
  );
}

export function LoginView() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const login = useLogin();
  const videoRef = useRef<HTMLVideoElement>(null);
  const nextPath = searchParams.get("next") || "/overview/executive";

  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [errors, setErrors] = useState({ email: "", password: "" });
  const [status, setStatus] = useState("");

  useEffect(() => {
    router.prefetch(nextPath.startsWith("/") ? nextPath : "/overview/executive");
  }, [router, nextPath]);

  useEffect(() => {
    const video = videoRef.current;
    if (!video) return;
    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    const sync = () => {
      if (document.hidden || motion.matches) {
        video.pause();
        return;
      }
      void video.play().catch(() => {});
    };
    document.addEventListener("visibilitychange", sync);
    motion.addEventListener("change", sync);
    sync();
    return () => {
      document.removeEventListener("visibilitychange", sync);
      motion.removeEventListener("change", sync);
    };
  }, []);

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (login.isPending) return;

    const next = {
      email: email.trim() ? "" : "Enter your email address.",
      password: password ? "" : "Enter your password.",
    };
    setErrors(next);
    setStatus("");
    if (next.email || next.password) return;

    login.mutate(
      { email: email.trim(), password },
      {
        onSuccess: () => router.push(nextPath.startsWith("/") ? nextPath : "/overview/executive"),
        onError: (err) => setStatus(getApiErrorMessage(err, "Invalid email or password")),
      },
    );
  };

  return (
    <main className="relative isolate min-h-svh overflow-hidden bg-[linear-gradient(135deg,oklch(0.9562_0.0207_261.77),oklch(0.929_0.0338_263.58))] font-jakarta text-[oklch(0.3295_0.0867_259.49)] max-[61.25rem]:overflow-auto">
      <div
        className="fixed inset-0 z-0 overflow-hidden bg-[oklch(0.9535_0.0219_263.19)_url(/media/login-poster.png)] bg-cover bg-[position:70%_bottom] bg-no-repeat"
        aria-hidden="true"
      >
        <video
          ref={videoRef}
          className="pointer-events-none absolute inset-0 h-full w-full object-cover object-[70%_bottom]"
          muted
          loop
          playsInline
          preload="metadata"
          poster="/media/login-poster.png"
          tabIndex={-1}
        >
          <source src="/media/login-hero.mp4" type="video/mp4" />
        </video>
      </div>

      <div className="relative z-[1] grid min-h-svh w-full grid-cols-[minmax(0,1fr)_minmax(0,27.5rem)] items-center gap-[clamp(1.5rem,3.2vw,3.625rem)] pb-7 pl-[clamp(2.5rem,10vw,11.25rem)] pr-[5vw] pt-7 max-[61.25rem]:grid-cols-1 max-[61.25rem]:px-[5vw] max-[61.25rem]:pb-7 max-[61.25rem]:pt-14">
        <section
          aria-labelledby="login-title"
          className="relative col-[2] w-[min(27.5rem,90vw)] max-w-[27.5rem] animate-card-enter justify-self-end overflow-hidden rounded-[1.25rem] border border-white/55 bg-white/85 p-7 shadow-[0_8px_32px_rgba(15,23,42,0.10)] backdrop-blur-lg supports-[backdrop-filter:blur(1rem)]:bg-white/40 motion-reduce:animate-none max-[61.25rem]:col-auto max-[61.25rem]:mx-4 max-[61.25rem]:justify-self-center dark:border-white/10 dark:bg-slate-900/85"
        >
          <div className="flex items-center gap-2.5">
            <span
              aria-hidden="true"
              className="grid h-9 w-9 place-items-center rounded-[0.625rem] bg-[linear-gradient(145deg,oklch(0.7339_0.1573_237.65),oklch(0.5443_0.2118_260.56)_54%,oklch(0.3091_0.1193_262.52))] bg-clip-text text-[2.5rem] font-extrabold italic leading-none text-transparent"
            >
              N
            </span>
            <span className="flex flex-col gap-0.5">
              <strong className="text-[1.125rem] font-extrabold tracking-[0.2em] text-[oklch(0.3091_0.1193_262.52)]">
                NEXUS
              </strong>
              <small className="text-[0.75rem] font-semibold text-[oklch(0.6094_0.0542_259.72)]">
                Infrastructure Monitor
              </small>
            </span>
          </div>

          <div className="mb-3.5 mt-[1.125rem]">
            <h1 id="login-title" className="text-[1.75rem] font-extrabold tracking-[-0.035em] text-slate-900 dark:text-slate-100">
              Welcome Back!
            </h1>
            <p className="mt-[0.3125rem] text-[0.875rem] font-medium text-[oklch(0.4111_0.0589_265.17)]">
              Sign in to your Nexus account
            </p>
          </div>

          <form className="grid gap-3" onSubmit={onSubmit} noValidate>
            <div className="grid gap-[0.4375rem]">
              <label htmlFor="nexus-email" className="text-[0.75rem] font-bold text-slate-800 dark:text-slate-200">
                Email Address
              </label>
              <div className={inputShell(Boolean(errors.email))}>
                <Mail size={18} aria-hidden="true" />
                <input
                  id="nexus-email"
                  type="email"
                  autoComplete="email"
                  value={email}
                  onChange={(e) => {
                    setEmail(e.target.value);
                    setErrors((c) => ({ ...c, email: "" }));
                  }}
                  aria-invalid={Boolean(errors.email)}
                  placeholder="you@company.com"
                  className={inputClass}
                />
              </div>
              {errors.email ? (
                <p className="text-[0.75rem] font-semibold text-destructive" role="alert">
                  {errors.email}
                </p>
              ) : null}
            </div>

            <div className="grid gap-[0.4375rem]">
              <label htmlFor="nexus-password" className="text-[0.75rem] font-bold text-slate-800 dark:text-slate-200">
                Password
              </label>
              <div className={inputShell(Boolean(errors.password))}>
                <LockKeyhole size={18} aria-hidden="true" />
                <input
                  id="nexus-password"
                  type={showPassword ? "text" : "password"}
                  autoComplete="current-password"
                  value={password}
                  onChange={(e) => {
                    setPassword(e.target.value);
                    setErrors((c) => ({ ...c, password: "" }));
                  }}
                  aria-invalid={Boolean(errors.password)}
                  placeholder="Enter your password"
                  className={inputClass}
                />
                <button
                  type="button"
                  className={cn(
                    "-me-[0.4375rem] grid h-[1.875rem] w-[1.875rem] place-items-center rounded-[0.4375rem] text-muted-foreground hover:bg-muted hover:text-foreground",
                    focus,
                  )}
                  onClick={() => setShowPassword((v) => !v)}
                  aria-label={showPassword ? "Hide password" : "Show password"}
                >
                  {showPassword ? <EyeOff size={18} /> : <Eye size={18} />}
                </button>
              </div>
              {errors.password ? (
                <p className="text-[0.75rem] font-semibold text-destructive" role="alert">
                  {errors.password}
                </p>
              ) : null}
            </div>

            <button
              type="submit"
              disabled={login.isPending}
              className={cn(
                "relative mt-0.5 flex min-h-12 w-full items-center justify-center gap-[0.5625rem] overflow-hidden rounded-[0.6875rem] border-0 bg-[linear-gradient(105deg,oklch(0.5443_0.2118_260.56),oklch(0.6257_0.1899_253.97)_55%,oklch(0.7339_0.1573_237.65))] text-[0.875rem] font-extrabold text-white shadow-[0_9px_20px_rgb(21_101_232/0.23)] hover:-translate-y-px disabled:cursor-wait disabled:opacity-[0.88]",
                focus,
              )}
            >
              {login.isPending ? (
                <>
                  <LoaderCircle size={19} className="animate-[spin_700ms_linear_infinite]" aria-hidden="true" />
                  Signing in…
                </>
              ) : (
                <>
                  <UserRound size={18} aria-hidden="true" />
                  Sign In
                  <ArrowRight size={18} className="absolute end-[1.125rem]" aria-hidden="true" />
                </>
              )}
            </button>
          </form>

          <p className="mb-0 mt-3 flex items-center justify-center gap-1.5 text-[0.75rem] text-muted-foreground">
            <LockKeyhole size={13} className="shrink-0" aria-hidden="true" />
            Encrypted connection. Your data is protected.
          </p>

          {status ? (
            <p
              className="mt-2 rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-center text-[0.75rem] font-semibold text-destructive"
              role="alert"
            >
              {status}
            </p>
          ) : null}
        </section>
      </div>
    </main>
  );
}

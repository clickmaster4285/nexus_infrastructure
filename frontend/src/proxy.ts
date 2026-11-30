import { NextResponse, type NextRequest } from "next/server";

const SESSION_COOKIE = "nexus_session";

function apiBase() {
  return process.env.NEXT_PUBLIC_API_URL;
}

async function sessionIsValid(token: string): Promise<boolean> {
  try {
    const res = await fetch(`${apiBase()}/auth/me`, {
      headers: { Cookie: `${SESSION_COOKIE}=${token}` },
      cache: "no-store",
    });
    return res.ok;
  } catch {
    return false;
  }
}

export async function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl;

  // Public routes
  if (pathname === "/login" || pathname.startsWith("/login/")) {
    return NextResponse.next();
  }

  const token = request.cookies.get(SESSION_COOKIE)?.value;
  if (!token) {
    const login = new URL("/login", request.url);
    login.searchParams.set("next", pathname);
    return NextResponse.redirect(login);
  }

  const ok = await sessionIsValid(token);
  if (!ok) {
    const login = new URL("/login", request.url);
    login.searchParams.set("next", pathname);
    const res = NextResponse.redirect(login);
    res.cookies.delete(SESSION_COOKIE);
    return res;
  }

  return NextResponse.next();
}

export const config = {
  matcher: [
    /*
     * Protect app pages; skip static assets and Next internals.
     */
    "/((?!_next/static|_next/image|favicon.ico|media/|nexus-mark\\.svg|.*\\.(?:svg|png|jpg|jpeg|gif|webp|mp4)$).*)",
  ],
};

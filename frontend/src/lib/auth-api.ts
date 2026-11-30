import { api } from "@/lib/api";

export type PublicUser = {
  id: string;
  email: string;
  name: string;
};

export type LoginInput = {
  email: string;
  password: string;
};

export type RegisterInput = LoginInput & {
  name?: string;
};

export async function login(input: LoginInput): Promise<PublicUser> {
  const { data } = await api.post<PublicUser>("/auth/login", input);
  return data;
}

export async function register(input: RegisterInput): Promise<PublicUser> {
  const { data } = await api.post<PublicUser>("/auth/register", input);
  return data;
}

export async function logout(): Promise<void> {
  await api.post("/auth/logout");
}

export async function getMe(): Promise<PublicUser> {
  const { data } = await api.get<PublicUser>("/auth/me");
  return data;
}

import type { Metadata } from "next";

import { SiteDetailDashboard } from "@/components/infrastructure/site-detail-dashboard";

export const metadata: Metadata = {
  title: "Site Details",
};

interface SiteDetailPageProps {
  params: Promise<{ siteId: string }>;
}

export default async function SiteDetailPage({ params }: SiteDetailPageProps) {
  const { siteId } = await params;
  return <SiteDetailDashboard siteId={siteId} />;
}

import type { Metadata } from "next";

import { ResourceDetailDashboard } from "@/components/resources/resource-detail-dashboard";

export const metadata: Metadata = {
  title: "Resource Details",
};

interface ResourceDetailPageProps {
  params: Promise<{ resourceId: string }>;
}

export default async function ResourceDetailPage({ params }: ResourceDetailPageProps) {
  const { resourceId } = await params;
  return <ResourceDetailDashboard resourceId={resourceId} />;
}

"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { AccessPoliciesSettings } from "@/components/settings/access-policies-settings";
import { useAuthStore } from "@/store/auth-store";
import { canManageAccessPolicies } from "@/lib/settings-access";
import { ListSkeleton } from "@/components/layout/list-skeleton";

export default function PolitiquesAbacPage() {
  const router = useRouter();
  const { user, isInitializing } = useAuthStore();

  useEffect(() => {
    if (isInitializing) return;
    if (!canManageAccessPolicies(user)) {
      router.replace("/parametres/compte");
    }
  }, [user, isInitializing, router]);

  if (isInitializing || !canManageAccessPolicies(user)) {
    return <ListSkeleton rows={4} />;
  }

  return <AccessPoliciesSettings />;
}

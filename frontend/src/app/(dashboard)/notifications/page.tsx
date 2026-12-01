"use client";

import { useCallback, useEffect, useState } from "react";
import { Bell, ArrowsClockwise, Checks } from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { PageFrame } from "@/components/layout/page-frame";
import { PageHeader } from "@/components/layout/page-header";
import { PagePanel } from "@/components/layout/page-panel";
import { ListSkeleton } from "@/components/layout/list-skeleton";
import { EmptyState } from "@/components/layout/empty-state";
import { NotificationItem } from "@/components/notifications/notification-item";
import { groupNotifications } from "@/lib/notification-utils";
import type { Notification } from "@/types/collaboration";
import {
  listNotifications,
  markAllNotificationsRead,
} from "@/services/collaboration.service";
import { useNotifications } from "@/context/notification-context";
import { toast } from "sonner";
import { getApiErrorMessage } from "@/lib/api-error";

export default function NotificationsPage() {
  const { openNotification, refresh: refreshCounts } = useNotifications();
  const [items, setItems] = useState<Notification[]>([]);
  const [unread, setUnread] = useState(0);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    try {
      const res = await listNotifications();
      setItems(res.data);
      setUnread(res.unread);
      await refreshCounts();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Chargement impossible"));
    } finally {
      setLoading(false);
    }
  }, [refreshCounts]);

  useEffect(() => {
    load();
  }, [load]);

  const handleOpen = async (n: Notification) => {
    try {
      await openNotification(n);
      await load();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Ouverture impossible"));
    }
  };

  const handleReadAll = async () => {
    try {
      await markAllNotificationsRead();
      await load();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Mise à jour impossible"));
    }
  };

  const groups = groupNotifications(items);

  return (
    <PageFrame>
      <PageHeader
        eyebrow="Activite"
        title="Notifications"
        description="Alertes workflows, partages et commentaires en temps reel."
        icon={<Bell className="h-6 w-6" weight="duotone" />}
        badge={
          unread > 0 ? (
            <span className="rounded-full bg-primary/15 px-2.5 py-0.5 text-xs font-medium text-accent-soft-foreground">
              {unread} non lue(s)
            </span>
          ) : undefined
        }
        actions={
          <>
            <Button
              variant="outline"
              size="sm"
              onClick={load}
              className="gap-1.5"
            >
              <ArrowsClockwise className="h-4 w-4" />
              Actualiser
            </Button>
            {unread > 0 && (
              <Button
                variant="outline"
                size="sm"
                onClick={handleReadAll}
                className="gap-1.5"
              >
                <Checks className="h-4 w-4" />
                Tout marquer lu
              </Button>
            )}
          </>
        }
      />

      <PagePanel
        title="Historique"
        subtitle={loading ? "Chargement..." : `${items.length} notification(s)`}
      >
        {loading ? (
          <ListSkeleton rows={5} />
        ) : items.length === 0 ? (
          <EmptyState
            title="Aucune notification"
            description="Les evenements importants s'afficheront ici des qu'ils seront emis."
            icon={<Bell className="h-6 w-6" weight="duotone" />}
          />
        ) : (
          <div className="space-y-8">
            {groups.map((group) => (
              <section key={group.key}>
                <h3 className="mb-3 text-xs font-semibold uppercase tracking-[0.14em] text-muted-foreground">
                  {group.title}
                </h3>
                <ul className="divide-y divide-border">
                  {group.items.map((n, index) => (
                    <NotificationItem
                      key={n.id}
                      notification={n}
                      index={index}
                      onClick={handleOpen}
                    />
                  ))}
                </ul>
              </section>
            ))}
          </div>
        )}
      </PagePanel>
    </PageFrame>
  );
}

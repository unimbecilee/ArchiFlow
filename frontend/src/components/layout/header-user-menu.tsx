"use client";

import Link from "next/link";
import { GearSix, SignOut } from "@phosphor-icons/react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useAuthStore } from "@/store/auth-store";
import { userDisplayName, userInitials } from "@/lib/user-display";
import { ROLE_LABELS, type PlatformRole } from "@/lib/roles";

export function HeaderUserMenu() {
  const { user, logout } = useAuthStore();
  const name = userDisplayName(
    user?.email,
    user?.first_name,
    user?.last_name,
  );
  const initials = userInitials(
    user?.email,
    user?.first_name,
    user?.last_name,
  );
  const roleKey = user?.role as PlatformRole | undefined;
  const roleLabel =
    roleKey && ROLE_LABELS[roleKey]
      ? ROLE_LABELS[roleKey]
      : (user?.role ?? "Utilisateur");

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          className="ml-1.5 flex h-8 w-8 items-center justify-center rounded-full bg-primary text-[11px] font-semibold text-primary-foreground ring-2 ring-background transition-colors hover:bg-primary-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/60 sm:h-9 sm:w-9"
          aria-label="Menu compte"
        >
          {initials}
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" sideOffset={8} className="w-64 p-1.5">
        <div className="px-2.5 py-2.5">
          <div className="flex items-center gap-2.5">
            <div
              className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-primary text-[11px] font-semibold text-primary-foreground"
              aria-hidden
            >
              {initials}
            </div>
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium text-foreground">
                {name}
              </p>
              <p className="truncate text-xs text-muted-foreground">
                {user?.email || "—"}
              </p>
            </div>
          </div>
          <dl className="mt-2.5 space-y-1 border-t border-border/70 pt-2.5 text-xs">
            <div className="flex items-baseline justify-between gap-3">
              <dt className="text-muted-foreground">Rôle</dt>
              <dd className="truncate font-medium text-foreground">
                {roleLabel}
              </dd>
            </div>
            {user?.department ? (
              <div className="flex items-baseline justify-between gap-3">
                <dt className="text-muted-foreground">Département</dt>
                <dd className="truncate font-medium text-foreground">
                  {user.department}
                </dd>
              </div>
            ) : null}
          </dl>
        </div>
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link href="/parametres/compte" className="cursor-pointer">
            <GearSix className="h-4 w-4" weight="regular" />
            Mon compte
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem
          destructive
          className="cursor-pointer"
          onSelect={() => {
            void logout();
          }}
        >
          <SignOut className="h-4 w-4" />
          Se déconnecter
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

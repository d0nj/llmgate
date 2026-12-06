CREATE TABLE `aliases` (
	`alias` text PRIMARY KEY NOT NULL,
	`target` text NOT NULL
);
--> statement-breakpoint
CREATE TABLE `client_keys` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`name` text DEFAULT '' NOT NULL,
	`key_hash` text NOT NULL,
	`prefix` text NOT NULL,
	`allowed_models` text DEFAULT '[]' NOT NULL,
	`monthly_budget_usd` real,
	`rpm_limit` integer,
	`tpm_limit` integer,
	`expires_at` integer,
	`created_at` integer DEFAULT 0 NOT NULL,
	`last_used_at` integer DEFAULT 0 NOT NULL,
	`revoked` integer DEFAULT 0 NOT NULL
);
--> statement-breakpoint
CREATE UNIQUE INDEX `client_keys_key_hash_unique` ON `client_keys` (`key_hash`);--> statement-breakpoint
CREATE TABLE `combo_models` (
	`combo_name` text NOT NULL,
	`position` integer NOT NULL,
	`model` text NOT NULL,
	PRIMARY KEY(`combo_name`, `position`),
	FOREIGN KEY (`combo_name`) REFERENCES `combos`(`name`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE TABLE `combos` (
	`name` text PRIMARY KEY NOT NULL,
	`strategy` text DEFAULT 'fallback' NOT NULL,
	`config` text DEFAULT '{}' NOT NULL
);
--> statement-breakpoint
CREATE TABLE `provider_configs` (
	`provider_id` text PRIMARY KEY NOT NULL,
	`config` text NOT NULL,
	FOREIGN KEY (`provider_id`) REFERENCES `providers`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE TABLE `provider_keys` (
	`id` integer PRIMARY KEY AUTOINCREMENT NOT NULL,
	`provider_id` text NOT NULL,
	`key` text NOT NULL,
	`cooldown_until` integer DEFAULT 0 NOT NULL,
	`backoff_level` integer DEFAULT 0 NOT NULL,
	`last_used` integer DEFAULT 0 NOT NULL,
	FOREIGN KEY (`provider_id`) REFERENCES `providers`(`id`) ON UPDATE no action ON DELETE cascade
);
--> statement-breakpoint
CREATE UNIQUE INDEX `provider_keys_provider_key` ON `provider_keys` (`provider_id`,`key`);--> statement-breakpoint
CREATE TABLE `providers` (
	`id` text PRIMARY KEY NOT NULL,
	`base_url` text DEFAULT '' NOT NULL
);
--> statement-breakpoint
CREATE TABLE `settings` (
	`key` text PRIMARY KEY NOT NULL,
	`value` text NOT NULL
);
--> statement-breakpoint
CREATE TABLE `usage_events` (
	`id` text PRIMARY KEY NOT NULL,
	`created_at` integer NOT NULL,
	`client_key_id` integer,
	`provider_id` text DEFAULT '' NOT NULL,
	`model` text DEFAULT '' NOT NULL,
	`requested_model` text DEFAULT '' NOT NULL,
	`strategy` text DEFAULT '' NOT NULL,
	`status` integer NOT NULL,
	`prompt_tokens` integer DEFAULT 0 NOT NULL,
	`completion_tokens` integer DEFAULT 0 NOT NULL,
	`cached_tokens` integer DEFAULT 0 NOT NULL,
	`cost_usd` real DEFAULT 0 NOT NULL,
	`latency_ms` integer DEFAULT 0 NOT NULL,
	`stream` integer DEFAULT 0 NOT NULL,
	`estimated` integer DEFAULT 0 NOT NULL,
	`fallback` integer DEFAULT 0 NOT NULL,
	`error` text,
	`session_id` text
);
--> statement-breakpoint
CREATE INDEX `usage_events_created_at` ON `usage_events` (`created_at`);--> statement-breakpoint
CREATE INDEX `usage_events_client_key` ON `usage_events` (`client_key_id`,`created_at`);--> statement-breakpoint
CREATE INDEX `usage_events_requested_model` ON `usage_events` (`requested_model`,`created_at`);
CREATE TABLE `request_attempts` (
	`request_id` text NOT NULL,
	`attempt` integer NOT NULL,
	`provider_id` text DEFAULT '' NOT NULL,
	`model` text DEFAULT '' NOT NULL,
	`key_id` integer,
	`status` integer DEFAULT 0 NOT NULL,
	`outcome` text DEFAULT '' NOT NULL,
	`latency_ms` integer DEFAULT 0 NOT NULL,
	`ttfb_ms` integer DEFAULT 0 NOT NULL,
	`error` text,
	`created_at` integer DEFAULT 0 NOT NULL,
	PRIMARY KEY(`request_id`, `attempt`)
);
--> statement-breakpoint
CREATE INDEX `request_attempts_created_at` ON `request_attempts` (`created_at`);
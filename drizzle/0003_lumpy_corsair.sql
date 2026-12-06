ALTER TABLE `request_attempts` ADD `error_class` text DEFAULT '' NOT NULL;--> statement-breakpoint
ALTER TABLE `request_attempts` ADD `retry_after_ms` integer DEFAULT 0 NOT NULL;
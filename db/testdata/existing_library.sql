CREATE TABLE `job_locks` (`id` text,`created_at` datetime,`updated_at` datetime,`deleted_at` datetime,`date` datetime,`name` text,`duration` integer,PRIMARY KEY (`id`));
CREATE TABLE `migrations` (`id` text,`created_at` datetime,`updated_at` datetime,`deleted_at` datetime,`date` datetime,`name` text,PRIMARY KEY (`id`));
CREATE TABLE `podcast_items` (`id` text,`created_at` datetime,`updated_at` datetime,`deleted_at` datetime,`podcast_id` text,`title` text,`summary` text,`episode_type` text,`duration` integer,`pub_date` datetime,`file_url` text,`guid` text,`image` text,`download_date` datetime,`download_path` text,`download_status` integer DEFAULT 0,`is_played` numeric DEFAULT false,`bookmark_date` datetime,`local_image` text,`file_size` integer,PRIMARY KEY (`id`),CONSTRAINT `fk_podcast_items_podcast` FOREIGN KEY (`podcast_id`) REFERENCES `podcasts`(`id`),CONSTRAINT `fk_podcasts_podcast_items` FOREIGN KEY (`podcast_id`) REFERENCES `podcasts`(`id`));
CREATE TABLE `podcast_tags` (`tag_id` text,`podcast_id` text,PRIMARY KEY (`tag_id`,`podcast_id`),CONSTRAINT `fk_podcast_tags_podcast` FOREIGN KEY (`podcast_id`) REFERENCES `podcasts`(`id`),CONSTRAINT `fk_podcast_tags_tag` FOREIGN KEY (`tag_id`) REFERENCES `tags`(`id`));
CREATE TABLE `podcasts` (`id` text,`created_at` datetime,`updated_at` datetime,`deleted_at` datetime,`title` text,`summary` text,`author` text,`image` text,`url` text,`last_episode` datetime,`is_paused` numeric DEFAULT false,PRIMARY KEY (`id`));
CREATE TABLE `settings` (`id` text,`created_at` datetime,`updated_at` datetime,`deleted_at` datetime,`download_on_add` numeric DEFAULT true,`initial_download_count` integer DEFAULT 5,`auto_download` numeric DEFAULT true,`append_date_to_file_name` numeric DEFAULT false,`append_episode_number_to_file_name` numeric DEFAULT false,`dark_mode` numeric DEFAULT false,`download_episode_images` numeric DEFAULT false,`generate_nfo_file` numeric DEFAULT false,`dont_download_deleted_from_disk` numeric DEFAULT false,`base_url` text,`max_download_concurrency` integer DEFAULT 5,`user_agent` text,PRIMARY KEY (`id`));
CREATE TABLE `tags` (`id` text,`created_at` datetime,`updated_at` datetime,`deleted_at` datetime,`label` text,`description` text,PRIMARY KEY (`id`));
CREATE INDEX `idx_job_locks_deleted_at` ON `job_locks`(`deleted_at`);
CREATE INDEX `idx_migrations_deleted_at` ON `migrations`(`deleted_at`);
CREATE INDEX `idx_podcast_items_deleted_at` ON `podcast_items`(`deleted_at`);
CREATE INDEX `idx_podcasts_deleted_at` ON `podcasts`(`deleted_at`);
CREATE INDEX `idx_settings_deleted_at` ON `settings`(`deleted_at`);
CREATE INDEX `idx_tags_deleted_at` ON `tags`(`deleted_at`);

INSERT INTO migrations (id,date,name) VALUES ('migration-1','2024-01-01 00:00:00+00:00','2020_11_03_04_42_SetDefaultDownloadStatus');
INSERT INTO job_locks (id,date,name,duration) VALUES ('lock-1','0001-01-01 00:00:00+00:00','DownloadMissingEpisodes',0);
INSERT INTO settings (id,download_on_add,initial_download_count,auto_download,append_date_to_file_name,append_episode_number_to_file_name,dark_mode,download_episode_images,generate_nfo_file,dont_download_deleted_from_disk,base_url,max_download_concurrency,user_agent)
  VALUES ('settings-1',0,2,1,1,0,1,0,0,1,'https://pods.example.com',3,'my-agent/1.0');
INSERT INTO podcasts (id,created_at,title,summary,author,image,url,last_episode,is_paused)
  VALUES ('podcast-daily','2024-01-01 09:00:00+00:00','The Daily','News','Someone','https://img.example.com/daily.jpg','https://feeds.example.com/daily','2024-03-04 10:00:00+00:00',0);
INSERT INTO podcasts (id,created_at,title,summary,author,image,url,last_episode,is_paused)
  VALUES ('podcast-cyrillic','2024-01-02 09:00:00+00:00','Это подкаст','','','','https://feeds.example.com/ru','2024-03-03 10:00:00+00:00',1);
INSERT INTO podcast_items (id,podcast_id,title,duration,pub_date,file_url,guid,download_date,download_path,download_status,is_played,bookmark_date,file_size)
  VALUES ('episode-downloaded','podcast-daily','Episode #3: What''s Next?',603,'2024-03-04 10:00:00+00:00','https://cdn.example.com/3.mp3','guid-3','2024-03-04 11:00:00+00:00','/assets/The Daily/Episode-3-What''s-Next.mp3',2,1,'2024-03-05 08:00:00+00:00',34);
INSERT INTO podcast_items (id,podcast_id,title,duration,pub_date,file_url,guid,download_path,download_status,is_played,bookmark_date,file_size)
  VALUES ('episode-skipped','podcast-daily','Pilot',601,'2024-03-02 10:00:00+00:00','https://cdn.example.com/1.mp3','guid-1','',3,0,'0001-01-01 00:00:00+00:00',0);
INSERT INTO podcast_items (id,podcast_id,title,duration,pub_date,file_url,guid,download_path,download_status,is_played,bookmark_date,file_size)
  VALUES ('episode-queued','podcast-cyrillic','Trailer',60,'2024-03-03 10:00:00+00:00','https://cdn.example.com/ru.mp3','guid-ru','',0,0,'0001-01-01 00:00:00+00:00',0);
INSERT INTO tags (id,label,description) VALUES ('tag-news','News','daily news');
INSERT INTO podcast_tags (tag_id,podcast_id) VALUES ('tag-news','podcast-daily');

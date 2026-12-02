# Factories and seeders

<!-- doctest:strict -->

A factory builds `@Entity` instances with believable default values, so a test
or a seeder states only the fields it cares about. A seeder fills a database
with known rows, from the command line or from a test. Both write through
`SqlRepository<T>` (see [Entities and repositories](06d-entities.md)), so their
rows join the current request or test transaction.

## Defining a factory

`gebweb.Factory<T>(database, EntityClass, definition)` takes a
`gebweb.Database`, a `db.Connection`, a `SqlRepository<T>` or `null` (for a
factory that only builds unsaved instances). The definition is a callable that
receives a `gebweb.FactoryContext` and returns the default field values:

<!-- doctest:file club.gb -->
```gb
module club;
import gebweb;

@Entity("teams")
export class Team {
    @Id
    ?int id = null;

    string name = "";
}

@Entity("players")
export class Player {
    @Id
    ?int id = null;

    int teamId = 0;

    string name = "";

    string position = "field";

    int rating = 0;

    bool captain = false;
}

export class TeamFactory extends gebweb.Factory<Team> {
    func TeamFactory(any database) {
        parent(database, Team);
        this.defineState("champions", {"name": "Champions"});
    }

    func definition(gebweb.FactoryContext f): dict<string, any> {
        return {"name": "Team ${f.n}"};
    }
}

export func players(any database): gebweb.Factory<Player> {
    let factory = gebweb.Factory<Player>(database, Player, func(gebweb.FactoryContext f): dict<string, any> {
        return {"name": "Player ${f.n}", "rating": 50 + f.n};
    });
    factory.sequence("position", ["keeper", "defence", "attack"]);
    factory.defineState("captain", {"captain": true, "rating": 90});
    return factory;
}

export func schema(gebweb.Database database): void {
    database.exec("create table teams (id integer primary key autoincrement, name text not null)");
    database.exec(
        "create table players (id integer primary key autoincrement, team_id integer not null, name text not null, position text not null, rating integer not null, captain integer not null)"
    );
}
```

A factory can also be a subclass that overrides `definition`, as
`TeamFactory` does, and names its states in its constructor.

`make` builds an unsaved instance. The values are applied in this order, each
replacing the one before:

1. the definition;
2. sequences, set with `sequence(field, values)`;
3. the named states passed to `state(...)`, in the order given;
4. the overrides passed to the call.

<!-- doctest:run -->
```gb
import club;
import io;

let players = club.players(null);
let first = players.make();
let second = players.make({"rating": 10});
let captain = players.state("captain").make({"name": "Ada"});
io.println("${first.name} ${first.position} ${first.rating}");
io.println("${second.name} ${second.position} ${second.rating}");
io.println("${captain.name} ${captain.position} ${captain.rating} ${captain.captain}");
io.println(players.make().captain);
io.println(first.id);
```

```text
Player 1 keeper 51
Player 2 defence 10
Ada attack 90 true
false
null
```

`f.n` counts the instances the factory has built, from 1, so values that must
be unique, such as names or email addresses, stay unique. `state(...)` returns
a builder with the states applied and leaves the factory unchanged. An unknown
state or a field the class does not have raises `ValueError`.

| Method | Returns | Effect |
|--------|---------|--------|
| `make(overrides = {})` | `T` | An unsaved instance. |
| `makeMany(count, overrides = {})` | `list<T>` | `count` unsaved instances. |
| `create(overrides = {})` | `T` | An instance inserted through the repository, with its generated id set. |
| `createMany(count, overrides = {})` | `list<T>` | `count` inserted instances. |
| `raw(overrides = {})` | `dict<string, any>` | The values the next instance would get. |
| `state(name, ...)` | `FactoryBuilder<T>` | The same methods, with the named states applied. Chain more `state` calls on it. |
| `defineState(name, overrides)` | the factory | Names a dict of values, or a callable taking the context and returning one. |
| `sequence(field, values)` | the factory | Gives the field the next entry of a list, cycling, or the result of a callable taking the context. |
| `seed(value)` | the factory | Reseeds the random generator. |
| `reset()` | the factory | Restarts `n` at 1 and the generator at its seed. |

A field value in the definition, a state or the overrides can also be a
callable taking the context; it is called once for each instance.

## Persisting and related factories

`create` inserts through `SqlRepository<T>`. A field value that is another
factory, or a `state(...)` builder, creates that row first and uses its id,
which is how foreign keys are filled:

<!-- doctest:run -->
```gb
import club;
import db;
import gebweb;
import io;

let database = gebweb.Database(db.Connection("sqlite", ":memory:"));
club.schema(database);
let teams = club.TeamFactory(database);
let players = club.players(database);

let a = players.create({"teamId": teams});
let b = players.create({"teamId": teams.state("champions")});
let squad = players.createMany(2, {"teamId": a.teamId});
io.println("${a.id} ${a.teamId} ${b.id} ${b.teamId}");
io.println(squad.length());
let repo = gebweb.SqlRepository<club.Team>(database, club.Team);
io.println((repo.find(b.teamId) as club.Team).name);
io.println(gebweb.SqlRepository<club.Player>(database, club.Player).count({"teamId": 1}));
```

```text
1 1 2 2
2
Champions
3
```

Inside an application, `gebweb.factory(app, Entity, definition)` builds a
factory on the app's `SqlRepository<Entity>`.

## Random values

Each factory owns a random generator seeded with 1, so a test gets the same
values on every run. `f.intBetween(min, max)` returns an int in the inclusive
range, `f.pick(list)` a random element, and `f.rng` is the `random.Generator`
itself for the `random` module's other functions. Call `seed(n)` for a
different, still repeatable, stream:

<!-- doctest:run -->
```gb
import club;
import gebweb;
import io;

func ratings(int seed): list<int> {
    let factory = gebweb.Factory<club.Player>(
        null,
        club.Player,
        func(gebweb.FactoryContext f): dict<string, any> {
            return {"rating": f.intBetween(1, 100)};
        }
    );
    factory.seed(seed);
    list<int> out = [];
    for (p in factory.makeMany(4)) {
        out.push(p.rating);
    }
    return out;
}

io.println(ratings(7) == ratings(7));
io.println(ratings(7) == ratings(8));
```

```text
true
false
```

## Factories in tests

A factory built on the app's database writes through `gebweb.Database`, so in
a `TestClient(app, {"transaction": true})` test its rows are visible to the
requests and disappear with `client.rollback()`:

<!-- doctest:run -->
```gb
import club;
import db;
import gebweb;
import io;

@Controller("/teams")
class TeamController extends gebweb.Controller {
    gebweb.SqlRepository<club.Team> teams;

    func TeamController(gebweb.SqlRepository<club.Team> teams) {
        this.teams = teams;
    }

    @Get("/count")
    func count(): dict<string, any> {
        return {"teams": this.teams.count()};
    }
}

let app = gebweb.app([], {"docs": false});
gebweb.useTransactions(app, db.Connection("sqlite", ":memory:"));
gebweb.useRepository(app, club.Team);
club.schema(gebweb.database(app));
gebweb.addControllers(app, [TeamController]);

let client = gebweb.TestClient(app, {"transaction": true});
club.TeamFactory(gebweb.database(app)).createMany(3);
io.println(client.get("/teams/count").text());
client.rollback();
io.println(gebweb.repositoryFor(app, club.Team).count());
```

```text
{"teams":3}
0
```

## Seeders

A seeder extends `gebweb.Seeder` and implements `run(database)`, which
receives the app's `gebweb.Database`. Seeders are built through the DI
container, so a constructor can ask for repositories or services. They run in
ascending `order()` (0 by default) and then by class name:

<!-- doctest:file club_seeders.gb -->
```gb
module club_seeders;
import club;
import gebweb;

export class TeamSeeder extends gebweb.Seeder {
    func order(): int {
        return 1;
    }

    func run(gebweb.Database database): void {
        club.TeamFactory(database).createMany(2);
    }
}

export class PlayerSeeder extends gebweb.Seeder {
    gebweb.SqlRepository<club.Team> teams;

    func PlayerSeeder(gebweb.SqlRepository<club.Team> teams) {
        this.teams = teams;
    }

    func order(): int {
        return 2;
    }

    func run(gebweb.Database database): void {
        let players = club.players(database);
        for (team in this.teams.findAll()) {
            players.state("captain").create({"teamId": team.id});
            players.createMany(3, {"teamId": team.id});
        }
    }
}
```

`gebweb.seed(app)` runs every loaded seeder. Pass a list of classes to choose
them, or a class name as `only` to run one; the order rule applies either way.
It returns the names in the order they ran:

<!-- doctest:run -->
```gb
import club;
import club_seeders;
import db;
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
gebweb.useTransactions(app, db.Connection("sqlite", ":memory:"));
gebweb.useRepository(app, club.Team);
club.schema(gebweb.database(app));

io.println(gebweb.seed(app, [club_seeders.PlayerSeeder, club_seeders.TeamSeeder]));
io.println(gebweb.repositoryFor(app, club.Player).count());
io.println(gebweb.seed(app, null, "TeamSeeder"));
io.println(gebweb.repositoryFor(app, club.Team).count());
```

```text
["TeamSeeder", "PlayerSeeder"]
8
["TeamSeeder"]
4
```

With `gebweb.useTransactions`, the seeders of one call run in one transaction:
if any seeder throws, every row of that call is rolled back and the error
propagates. Inside an open request or test transaction they join it instead, so
a `TestClient(app, {"transaction": true})` test can seed and then roll back.
Without `useTransactions`, seeders use the `db.Connection` registered with
`gebweb.registerInstance` and each statement commits on its own.

### `gebweb db seed`

From the project directory, the CLI runs the app's seeders against the
database the app configures:

```sh
gebweb db seed
gebweb db seed --class TeamSeeder
gebweb db seed --entry src/main.gb
```

The command runs the entry (`src/main.gb` by default) with `GEBWEB_SEED` set.
When the entry reaches `gebweb.cli` or `gebweb.serve`, Gebweb runs the
discovered seeders instead of serving, so the app opens its connection and
builds its container exactly as it does at startup. Import the seeder modules
from the app so they are loaded. It prints `seeded <Class>` for each seeder,
and exits with 1 when a seeder fails, when `--class` names no seeder, or when
the entry never reaches `gebweb.cli` or `gebweb.serve`.

## Reference

- `gebweb.Factory<T>(database, EntityClass, definition = null)`: a
  `gebweb.Database`, `db.Connection`, `SqlRepository<T>` or `null`, the entity
  class, and `func(gebweb.FactoryContext f): dict<string, any>`. Subclasses
  override `definition(f)`.
- `gebweb.FactoryContext`: `n`, `rng`, `attributes` (the values so far),
  `intBetween(min, max)`, `pick(list)`, `cycle(list)`.
- `gebweb.FactoryBuilder<T>`: what `state(...)` returns.
- `gebweb.factory(app, Entity, definition = null)`.
- `gebweb.Seeder`: `run(database)`, `order()`.
- `gebweb.seed(app, classes = null, only = "")`.
- `gebweb db seed [--class NAME] [--entry PATH]`.
